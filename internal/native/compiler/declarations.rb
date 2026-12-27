# Declarations are inspected, never executed. Preserve registration order in
# each class and put the superclass's registrations before its descendants'.
module Declarations
  # Only a direct subclass whose entire body declares it abstract can
  # provide independent tables to descendants. Other model inheritance
  # would need STI, inherited callbacks or connection configuration.
  def identify_abstract_records
    primary = false
    @types.each do |owner, node|
      next unless @parents[owner] == self.class::RECORD
      members = statements(node.body)
      next unless members.one?
      marker = members.first
      next unless marker.is_a?(Prism::CallNode) && !marker.block && !marker.safe_navigation?
      if marker.name == :primary_abstract_class && !marker.receiver && !marker.arguments
        reject(marker, "multiple primary abstract records") if primary
        primary = true
      elsif marker.name == :abstract_class= && marker.receiver.is_a?(Prism::SelfNode)
        value = one(marker.arguments&.arguments.to_a, marker)
        next unless value.is_a?(Prism::TrueNode)
      else
        next
      end
      @abstract[owner] = true
    end
  end

  # SQL uses a fixed table, connection and primary key. A custom getter or
  # writer could redirect a read or write after the bindings were generated.
  STORAGE_METADATA = %w[table_name table_name_prefix table_name_suffix quoted_table_name
                        compute_table_name reset_table_name full_table_name_prefix full_table_name_suffix
                        primary_key primary_keys quoted_primary_key get_primary_key reset_primary_key
                        base_class abstract_class abstract_class? model_name inheritance_column
                        pluralize_table_names connection connection_pool with_connection
                        connection_specification_name query_constraints_list].freeze

  def check_storage_metadata(owner, node, key)
    if model?(owner) && STORAGE_METADATA.include?(key.to_s.delete_suffix("="))
      reject(node, "unsupported record metadata override")
    end
  end

  # Framework-owned construction and dispatch are implemented by the
  # generated host. Never accept an override the host would silently bypass.
  def check_framework_overrides(owner, members)
    controller = controller?(owner)
    return unless controller || model?(owner)
    members.grep(Prism::DefNode).each do |member|
      check_storage_metadata(owner, member, member.name) if member.receiver
      hooks = if member.receiver
        controller ? %i[new allocate action dispatch action_methods make_response!] : %i[new allocate instantiate instantiate_instance_of]
      elsif controller
        %i[initialize dispatch process process_action send_action action_name action_name= set_request! set_response!
           run_callbacks _run_process_action_callbacks rescue_with_handler]
      else
        %i[initialize init_with init_with_attributes save save! valid? create_or_update
           _create_record _update_record destroy destroy_row _delete_row]
      end
      reject(member, "unsupported framework override") if hooks.include?(member.name)
    end
  end

  def install(owner, members)
    return if @abstract.key?(owner)
    # The runtime carries exception classes, not custom exception objects.
    if lineage(owner).last == "StandardError" &&
       (lookup(owner, false, "initialize") || lookup(owner, true, "exception") || lookup(owner, false, "exception"))
      reject(@types[owner], "unsupported exception construction")
    end
    check_framework_overrides(owner, members)
    check_base_declarations(owner, members) if lineage(owner).last == self.class::BASE
    model(owner, members) if model?(owner)
    members.each do |node|
      case node
      when Prism::ClassNode, Prism::ModuleNode, Prism::DefNode
        next # registered separately
      when Prism::ConstantWriteNode
        check_initializer(node.value)
        body = Function.new(self, owner, true).initializer(node.value)
        register("constant", owner, "#{quote(node.name)}, #{body}")
      when Prism::CallNode
        declaration(owner, node)
      else reject(node, "unsupported class declaration")
      end
    end
  end

  # Constants are lazy in the generated server. Do not postpone or discard a
  # class-load write, remote call, or application-specific initialization.
  def check_initializer(node)
    case node
    when Prism::CallNode
      pair = [node.receiver&.slice, node.name]
      unless [[nil, :URI], ["ENV", :fetch], ["ENV", :[]], ["Redis", :new]].include?(pair) ||
          (node.name == :freeze && node.receiver.is_a?(Prism::HashNode))
        reject(node, "unsupported constant initializer")
      end
    when Prism::ConstantReadNode
      reject(node, "unsupported initializer reference") unless %i[ENV Redis].include?(node.name)
    when Prism::IntegerNode, Prism::StringNode, Prism::SymbolNode, Prism::TrueNode,
         Prism::FalseNode, Prism::NilNode, Prism::HashNode, Prism::AssocNode,
         Prism::ArrayNode, Prism::KeywordHashNode, Prism::ArgumentsNode, Prism::StatementsNode,
         Prism::InterpolatedStringNode, Prism::EmbeddedStatementsNode
      # Recursively check the contents, including interpolations.
    else reject(node, "unsupported initializer expression")
    end
    node.compact_child_nodes.each { |child| check_initializer(child) }
  end

  ATTRIBUTE_CALLS = %i[attr_reader attr_writer attr_accessor].freeze
  ATTRIBUTE_HOOKS = %w[attr_reader attr_writer attr_accessor method_added inherited private public protected].freeze

  # Only validated identifiers enter these fixed templates. Parse them as
  # ordinary methods, without evaluating class bodies or calling the DSL.
  def collect_attributes(owner, node, visibility)
    args = node.arguments&.arguments.to_a
    if node.receiver || node.block || args.empty? || visibility == :protected
      reject(node, "unsupported attribute declaration")
    end
    definitions = {}
    args.each do |arg|
      field = name(arg)
      unless field.match?(/\A[a-z_]\w*\z/) && !%w[initialize method_missing].include?(field)
        reject(arg, "unsupported attribute name")
      end
      sources = {}
      sources[field] = "def #{field}; @#{field}; end" unless node.name == :attr_writer
      sources["#{field}="] = "def #{field}=(value); @#{field} = value; end" unless node.name == :attr_reader
      sources.each do |method, source|
        key = [owner, false, method]
        reject(arg, "duplicate attribute method") if @methods.key?(key) || definitions.key?(key)
        parsed = Prism.parse(source)
        reject(arg, "invalid attribute syntax") unless parsed.success?
        body = one(statements(parsed.value.statements), arg)
        reject(arg, "invalid attribute method") unless body.is_a?(Prism::DefNode) && body.name.to_s == method
        definitions[key] = [body, visibility == :public]
      end
    end
    @methods.merge!(definitions)
  end

  # Inheritance and singleton methods can only be checked once every file
  # has been indexed. Framework classes have their own attribute protocols.
  def check_attribute_owner(owner, node, args)
    chain = lineage(owner)
    reject(node, "expected a plain attribute class") unless chain.last.empty?
    args.each do |arg|
      reject(arg, "duplicate attribute method") if @accessors.key?([owner, name(arg)])
    end
    chain.each do |base|
      if ATTRIBUTE_HOOKS.any? { |key| @methods.key?([base, true, key]) || @accessors.key?([base, key]) }
        reject(node, "overridden attribute declaration")
      end
    end
  end

  def declaration(owner, node)
    args = node.arguments&.arguments.to_a
    return if model?(owner) && %i[table_name= primary_key=].include?(node.name)
    reject(node, "unsupported declaration receiver") if node.receiver
    if node.name == :rescue_from && controller?(owner) && !args.empty? && node.block.is_a?(Prism::BlockNode)
      classes = names(args.map { |arg| constant(owner, arg, exception: true) })
      return register("rescue", owner, "#{classes}, #{Function.new(self, owner).callback(node.block)}")
    end
    reject(node, "unsupported declaration block") if node.block
    case node.name
    when :private, :public, :protected
      reject(node, "expected bare visibility") unless args.empty?
    when :before_action, :skip_before_action
      reject(node, "expected controller") unless controller?(owner)
      before(owner, node, args.dup)
    when :has_many, :belongs_to
      reject(node, "expected record class") unless model?(owner)
      association(owner, node, args)
    when *ATTRIBUTE_CALLS
      check_attribute_owner(owner, node, args)
    when :thread_mattr_accessor
      key = name(one(args, node))
      check_storage_metadata(owner, node, key)
      # Active Support adds instance methods too. A class-only accessor
      # must never dispatch to a shadowed reader or writer.
      if lookup(owner, false, key) || lookup(owner, false, "#{key}=")
        reject(node, "conflicting thread accessor")
      end
      register("accessor", owner, quote(key))
    else reject(node, "unsupported class call")
    end
  end

  def identifiers(arg)
    return "nil" unless arg
    values = arg.is_a?(Prism::ArrayNode) ? arg.elements : [arg]
    reject(arg, "empty filter") if values.empty?
    names(values.map { |item| name(item) })
  end

  def condition(owner, options)
    arg = options["if"] || options["unless"]
    return "nil" unless arg
    expr = if arg.is_a?(Prism::LambdaNode)
      "(#{Function.new(self, owner).callback(arg)})(c)"
    else
      key = name(arg)
      check_method(owner, false, key, arg, 0)
      "c.invoke(#{quote(key)}, nil, nil)"
    end
    expr = "!truth(#{expr})" if options["unless"]
    "func(c *frame) any { return #{expr} }"
  end

  def before(owner, node, args)
    options = {}
    if args.last.is_a?(Prism::KeywordHashNode)
      args.pop.elements.each do |pair|
        reject(pair, "expected named options") unless pair.is_a?(Prism::AssocNode) && pair.key.is_a?(Prism::SymbolNode)
        key = name(pair.key)
        reject(pair, "unsupported filter option") unless %w[if unless only except].include?(key) && !options.key?(key)
        options[key] = pair.value
      end
    end
    if (options["if"] && options["unless"]) || (options["only"] && options["except"]) || args.empty?
      reject(node, "unsupported filter combination")
    end
    skip = node.name == :skip_before_action
    if skip && (options["if"] || options["unless"]) && (options["only"] || options["except"])
      reject(node, "mixed callback skip conditions")
    end
    only, except = identifiers(options["only"]), identifiers(options["except"])
    test = condition(owner, options)
    args.each do |arg|
      key = name(arg)
      check_method(owner, false, key, arg, 0)
      prior = lineage(owner).any? { |base| @filters[[base, key]] }
      reject(arg, "missing or duplicate callback registration") unless prior == skip
      @filters[[owner, key]] = true unless skip
      register("before", owner, "#{quote(key)}, #{only}, #{except}, #{skip}, #{test}, #{options.key?("unless")}")
    end
  end

  def model(owner, members)
    members.grep(Prism::DefNode).each do |member|
      # Generated assignments bind columns directly. A user-defined writer
      # could validate, normalize or reject a value before that binding.
      if !member.receiver && (member.name.to_s.match?(/\A[[:word:]]+=\z/) ||
          %i[[]= write_attribute _write_attribute assign_attributes _assign_attributes _assign_attribute].include?(member.name))
        reject(member, "custom record writer is unsupported")
      end
      if %i[as_json to_json serializable_hash attributes attribute_names read_attribute_for_serialization].include?(member.name)
        reject(member, "custom record serialization is unsupported")
      end
    end
    settings = {}
    members.grep(Prism::CallNode).each do |node|
      next unless %i[table_name= primary_key=].include?(node.name)
      unless node.receiver.is_a?(Prism::SelfNode) && !node.block && !settings.key?(node.name)
        reject(node, "unsupported record setting")
      end
      settings[node.name] = name(one(node.arguments&.arguments.to_a, node))
    end
    table = settings[:table_name=] || ActiveSupport::Inflector.tableize(owner)
    key = settings[:primary_key=] || "id"
    reject(@types[owner], "unsupported record identifier") unless [table, key].all? { |s| s.match?(/\A[a-zA-Z_]\w*\z/) }
    register("model", owner, "#{quote(table)}, #{quote(key)}")
  end

  def association(owner, node, args)
    reject(node, "unsupported association options") unless args.one? || (node.name == :has_many && args.size == 2)
    key = name(args.first)
    reject(node, "duplicate association") if @links[[owner, key]]
    @links[[owner, key]] = true
    target = node.name == :has_many ? ActiveSupport::Inflector.classify(key) : ActiveSupport::Inflector.camelize(key)
    reject(node, "missing associated model") unless model?(target)
    foreign = node.name == :has_many ? ActiveSupport::Inflector.foreign_key(owner) : "#{key}_id"
    order = ""
    if (scope = args[1])
      reject(scope, "expected static order") unless scope.is_a?(Prism::LambdaNode) && !scope.parameters
      call = one(statements(scope.body), scope)
      unless call.is_a?(Prism::CallNode) && !call.receiver && !call.block && call.name == :order
        reject(call, "expected order by one column")
      end
      order = name(one(call.arguments&.arguments.to_a, call))
    end
    unless [key, foreign, order].all? { |s| s.empty? || s.match?(/\A[a-zA-Z_]\w*\z/) }
      reject(node, "unsupported association identifier")
    end
    values = [key, node.name, target, foreign, order]
    register("association", owner, values.map { |v| quote(v) }.join(","))
  end
end
