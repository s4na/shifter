require "active_support/inflector"

class APICompiler
  include Syntax
  include Declarations
  include APIScope
  include ControllerConcerns
  include BaseControllers

  API = "ActionController::API"
  BASE = "ActionController::Base"
  RECORD = "ActiveRecord::Base"
  LIBRARIES = %w[digest net/http json uri redis active_support/concern
                 active_support/core_ext/module/attribute_accessors_per_thread].freeze
  SERVICES = {"JSON" => %w[parse generate], "Digest::SHA256" => %w[hexdigest], "Redis" => %w[new],
              "Net::HTTP" => %w[start], "ENV" => %w[fetch []]}.freeze
  BUILTINS = SERVICES.keys + %w[Net::HTTPSuccess String Hash Integer Array TrueClass FalseClass NilClass
                               Symbol Float StandardError RuntimeError ArgumentError KeyError ActiveRecord::Rollback] + [RECORD]
  RELATION = %w[where order joins preload lock group limit find find_by exists? first pluck count insert upsert
                delete_all to_a index_by map each sum as_json length size empty? any? include? transaction].freeze

  ARRAY_ITERATORS = %w[select reject filter_map flat_map each_with_index].freeze
  ARRAY_CALLS = (ARRAY_ITERATORS + %w[all? none? to_h]).freeze
  BLOCKS = (ARRAY_CALLS + %w[index_by map each sum any? merge fetch start transaction]).freeze
  # Calls with dynamic receivers must have a possible implementation. A
  # zero-argument reader on a record may be a database column unavailable here.
  MEMBERS = RELATION + %w[is_a? nil? == != ! to_s present? blank? presence bytesize to_i + match? gsub zero?
                          between? -@ > >= < <= - * / % freeze [] []= fetch key? dig keys slice merge << min
                          not require permit create! destroy! update! reload host port path get setex post body read
                          query_parameters path_parameters get_header has_header? media_type set_header] + ARRAY_CALLS

  def initialize_index(scoped)
    @types, @parents, @methods, @values, @filters, @accessors = {}, {}, {}, {}, {}, {}
    @registrations, @enclosing, @links = [], {}, {}
    @scoped, @omitted, @abstract = scoped, {}, {}
  end

  def compile(files, actions)
    initialize_index(!actions.nil?)
    files.sort.each do |_, source|
      parsed = Prism.parse(source)
      reject(nil, "invalid Ruby source") unless parsed.success? && parsed.source.source.encoding == Encoding::UTF_8
      statements(parsed.value.statements).each { |node| collect(node, "") }
    end
    @types.each_key { |owner| resolve_parent(owner) }
    isolate_framework if @scoped
    identify_abstract_records if @scoped
    @types.each_key do |owner|
      reject(@types[owner], "record inheritance is unsupported") if model?(@parents[owner])
    end
    order = (@types.keys - @omitted.keys).sort_by { |owner| lineage(owner).size }
    expanded = expand_concerns(order)
    @instance_methods = @methods.keys.reject { |_, static, _| static }.map(&:last)
    @records = @types.keys.any? { |owner| model?(owner) }
    order.each { |owner| register("define", owner, quote(@parents.fetch(owner))) }
    order.each { |owner| install(owner, expanded.fetch(owner) { statements(@types[owner].body) }) }
    actions&.each { |binding, owner| action(binding, owner) }
    code = @methods.map.with_index do |((owner, static, key), (node, visible, protected_method)), i|
      identifier = "nativeMethod#{i}"
      register("method", owner, "#{quote(key)}, #{static}, #{visible}, #{identifier}")
      register("markProtected", owner, quote(key)) if protected_method
      Function.new(self, owner, static).method_body(identifier, node)
    end
    code << "func install(v *vm) {\n#{@registrations.join("\n")}\n}"
    code.join("\n\n")
  end

  def constant(owner, node, exception: false)
    path = resolve_constant(owner, node, exception)
    if exception && (path == "ENV" || @values.key?(path) || lookup(path, true, "==="))
      reject(node, "unsupported rescue matcher")
    end
    path
  end

  def resolve_constant(owner, node, exception)
    label = constant_name(node)
    # A compact class path (A::B) does not add A to Module.nesting.
    scope = owner
    if (origin = @concern_scopes[node])
      # A flattened concern cannot declare constants of its own.
      owner, scope = origin, @enclosing.fetch(origin).delete_suffix("::")
    end
    until scope.empty?
      full = scoped_constant(scope, label, node)
      return full if full
      scope = @enclosing.fetch(scope).delete_suffix("::")
    end
    lineage(owner).drop(1).each do |base|
      full = scoped_constant(base, label, node)
      return full if full
    end
    # Framework and adapter exception classes may only appear in a rescue.
    check_boundary(node, label)
    return label if exception && (!@scoped || EXCEPTIONS.include?(label))
    return label if @types.key?(label) || BUILTINS.include?(label)
    reject(node, "unresolved constant")
  end
  private :resolve_constant

  def check_method(owner, static, key, node, arity, public_only = false)
    method, visible = lookup(owner, static, key)
    reject(node, "missing or inaccessible method") if !method || (public_only && !visible)
    MethodParameters.new(method.parameters).check(node, arity)
    method
  end

  def check_selector(node, key, arity)
    if ARRAY_CALLS.include?(key)
      call = node if node.is_a?(Prism::CallNode)
      # An application method can share a name with an array operation.
      unless call&.block || call&.receiver.is_a?(Prism::ArrayNode)
        return if @instance_methods.include?(key)
        return if @records && arity.zero? && key.match?(/\A[a-z_]\w*\z/)
      end
      reject(node, "unexpected array argument") unless arity.zero?
      reject(node, "expected array block") if ARRAY_ITERATORS.include?(key) && !call&.block
      # A symbol would forward the index as an extra method argument.
      if key == "each_with_index" && call&.block.is_a?(Prism::BlockArgumentNode)
        reject(node, "expected explicit index block")
      end
    end
    return if MEMBERS.include?(key) || @instance_methods.include?(key)
    return if @records && arity.zero? && key.match?(/\A[a-z_]\w*\z/)
    reject(node, "unsupported receiver method")
  end

  def check_call(owner, static, node, arity)
    key = node.name.to_s
    receiver = node.receiver
    trailing = node.arguments&.arguments&.last
    if trailing.is_a?(Prism::KeywordHashNode) && trailing.elements.any? { |pair| pair.is_a?(Prism::AssocSplatNode) }
      unless key == "start" && receiver.is_a?(Prism::ConstantPathNode) && constant(owner, receiver) == "Net::HTTP"
        reject(node, "unsupported keyword expansion")
      end
    end
    check_parameters(node, key, receiver) if (controller?(owner) && !static) || %w[require permit].include?(key)
    reject(node, "unsupported any? pattern") if key == "any?" && arity.positive?
    reject(node, "unsupported block method") if node.block && !BLOCKS.include?(key)
    if receiver.is_a?(Prism::ConstantReadNode) || receiver.is_a?(Prism::ConstantPathNode)
      owner, static = constant(owner, receiver), true
      return dynamic(node, key, arity) if @values.key?(owner)
      return service(owner, key, node, arity) if SERVICES[owner]&.include?(key)
    elsif receiver && !receiver.is_a?(Prism::SelfNode)
      return dynamic(node, key, arity)
    end
    if lookup(owner, static, key)
      reject(node, "unexpected block") if node.block
      return check_method(owner, static, key, node, arity, receiver && !receiver.is_a?(Prism::SelfNode))
    end
    unless receiver
      return if (key == "raise" && arity <= 2 || key == "URI" && arity == 1) && !node.block
      if controller?(owner) && !static && !node.block
        return if arity.zero? && %w[request response params].include?(key)
        return if arity == 1 && key == "head"
        return render(node.arguments.arguments.first) if arity == 1 && key == "render"
      end
    end
    if model?(owner) || owner == RECORD
      return if static && RELATION.include?(key)
      return if static && model?(owner) && key == "create!" && arity == 1 && !node.block
      return if !static && (arity.zero? || %w[slice [] update! destroy! reload].include?(key))
    elsif static && key == "new" && @types[owner].is_a?(Prism::ClassNode) && !node.block
      return check_method(owner, false, "initialize", node, arity) if lookup(owner, false, "initialize")
      return if arity.zero?
    end
    if static && @accessors[[owner, key.delete_suffix("=")]]
      return if arity == (key.end_with?("=") ? 1 : 0) && !node.block
    end
    reject(node, "unsupported method invocation")
  end

  private

  # Once a namespace is bound, a missing member must not fall through to
  # another module with the same name in an outer scope.
  def scoped_constant(scope, label, node)
    full = "#{scope}::#{label}"
    check_boundary(node, full)
    return full if @types.key?(full) || @values.key?(full)
    return unless label.include?("::")
    root = "#{scope}::#{label.partition("::").first}"
    reject(node, "shadowed constant path") if @types.key?(root) || @values.key?(root)
    nil
  end

  def params?(value)
    value.is_a?(Prism::CallNode) && value.name == :params && !value.receiver
  end

  def check_parameters(node, key, receiver)
    if receiver && %w[require permit].include?(key)
      args = node.arguments&.arguments.to_a
      unless !node.block && !args.empty? && (key == "permit" || args.one?) &&
          args.all? { |arg| arg.is_a?(Prism::SymbolNode) || arg.is_a?(Prism::StringNode) }
        reject(node, "expected literal parameter keys")
      end
    end
    if params?(receiver) && !%w[require permit [] key? include? fetch dig keys empty? size length].include?(key)
      reject(node, "unsupported parameter operation")
    end
    if %w[insert upsert create! update! where find_by].include?(key) && node.arguments&.arguments.to_a.any? { |arg| params?(arg) }
      reject(node, "unfiltered parameter assignment")
    end
  end

  def service(owner, key, node, arity)
    return http_start(node, arity) if owner == "Net::HTTP"
    reject(node, "unexpected service block") if node.block
    if owner == "Redis"
      keys = option_keys(one(node.arguments&.arguments.to_a, node))
      unless keys.include?("url") && (keys - %w[url timeout]).empty?
        reject(node, "unsupported cache options")
      end
    elsif owner == "JSON" && key == "parse" && arity == 2
      unless option_keys(node.arguments.arguments.last) == ["allow_duplicate_key"]
        reject(node, "unsupported parser options")
      end
    elsif arity != 1 && !(owner == "ENV" && key == "fetch" && arity == 2)
      reject(node, "wrong service arity")
    end
  end

  def http_start(node, arity)
    reject(node, "expected HTTP session block") unless node.block && (2..3).cover?(arity)
    return if arity == 2
    arg = node.arguments.arguments.last
    if arg.is_a?(Prism::KeywordHashNode) && arg.elements.one? && arg.elements.first.is_a?(Prism::AssocSplatNode)
      arg = arg.elements.first.value
      return unless arg.is_a?(Prism::HashNode) # Dynamic ** keys checked by the service.
    end
    unless (option_keys(arg) - %w[open_timeout read_timeout write_timeout]).empty?
      reject(arg, "unsupported HTTP option")
    end
  end

  def option_keys(arg)
    unless arg.is_a?(Prism::HashNode) || arg.is_a?(Prism::KeywordHashNode)
      reject(arg, "expected options")
    end
    arg.elements.map do |pair|
      reject(pair, "expected option key") unless pair.is_a?(Prism::AssocNode) && pair.key.is_a?(Prism::SymbolNode)
      name(pair.key)
    end
  end

  def render(arg)
    keys = option_keys(arg)
    unless keys.uniq == keys && (keys - %w[json plain status]).empty? && (keys & %w[json plain]).one?
      reject(arg, "unsupported render options")
    end
  end

  def dynamic(node, key, arity)
    access = node.receiver
    if node.safe_navigation? && access.is_a?(Prism::CallNode) && access.receiver
      return if @accessors.key?([access.receiver.slice, access.name.to_s])
    end
    check_selector(node, key, arity)
  end

  def resolve_parent(owner)
    parent, scope = @parents.fetch(owner), @enclosing.fetch(owner)
    return if parent.empty? || @types[owner].is_a?(Prism::ModuleNode)
    reject(@types[owner], "invalid parent") if parent == "Module"
    until scope.empty?
      full = scope + parent
      if @types.key?(full)
        @parents[owner] = full
        break
      end
      scope = @enclosing.fetch(scope.delete_suffix("::"))
    end
    reject(@types[owner], "cannot inherit a module") if @types[@parents[owner]].is_a?(Prism::ModuleNode)
  end

  def collect(node, prefix)
    if prefix.empty? && node.is_a?(Prism::CallNode) && !node.receiver && !node.block && node.name == :require
      arg = one(node.arguments&.arguments.to_a, node)
      return if arg.is_a?(Prism::StringNode) && LIBRARIES.include?(arg.unescaped)
    end
    klass = node.is_a?(Prism::ClassNode)
    reject(node, "expected a class or module") unless klass || node.is_a?(Prism::ModuleNode)
    owner = prefix + constant_name(node.constant_path)
    if @scoped && @enclosing[owner] == prefix && namespace?(@types[owner]) && namespace?(node)
      statements(node.body).each { |member| collect(member, "#{owner}::") }
      return
    end
    if @types.key?(owner) || @values.key?(owner) || BUILTINS.include?(owner) || [API, BASE, "Module"].include?(owner)
      reject(node, "duplicate or reserved class")
    end
    parent = klass ? (node.superclass ? constant_name(node.superclass) : "") : "Module"
    members = statements(node.body)
    @types[owner], @enclosing[owner], @parents[owner] = node, prefix, parent
    visibility = :public
    members.each do |member|
      visibility = collect_member(owner, member, visibility)
    end
  end

  def collect_member(owner, member, visibility)
    case member
    when Prism::ClassNode, Prism::ModuleNode
      collect(member, "#{owner}::")
    when Prism::DefNode
      reject(member, "unsupported method receiver") if member.receiver && !member.receiver.is_a?(Prism::SelfNode)
      static = !!member.receiver
      key = [owner, static, member.name.to_s]
      reject(member, "duplicate method") if @methods.key?(key)
      visible = static || (visibility == :public && member.name != :initialize)
      @methods[key] = [member, visible, !static && visibility == :protected && member.name != :initialize]
    when Prism::ConstantWriteNode
      full = "#{owner}::#{member.name}"
      reject(member, "duplicate constant") if @types.key?(full) || @values.key?(full)
      @values[full] = true
    when Prism::CallNode
      visibility = member.name if %i[private protected public].include?(member.name)
      collect_attributes(owner, member, visibility) if ATTRIBUTE_CALLS.include?(member.name)
      if member.name == :thread_mattr_accessor
        @accessors[[owner, name(one(member.arguments&.arguments.to_a, member))]] = true
      end
    end
    visibility
  end

  def lineage(owner)
    result = []
    while @types.key?(owner)
      reject(@types[owner], "cyclic inheritance") if result.include?(owner)
      result << owner
      owner = @parents.fetch(owner)
    end
    unless ["", "Module", API, RECORD, "StandardError"].include?(owner) ||
        (@scoped && (owner == BASE || FRAMEWORK.include?(owner)))
      reject(@types[result.last], "unresolved parent") unless result.empty?
    end
    result << owner
  end

  def model?(owner)
    @types.key?(owner) && !@abstract.key?(owner) && lineage(owner).last == RECORD
  end

  def controller?(owner)
    @types.key?(owner) && [API, BASE].include?(lineage(owner).last)
  end

  def lookup(owner, static, key)
    @methods[method_key(owner, static, key)]
  end

  def method_key(owner, static, key)
    lineage(owner).each do |base|
      id = [base, static, key]
      return id if @methods.key?(id)
    end
    nil
  end

  def action(binding, owner)
    path, _, key = binding.partition("#")
    unless !key.empty? && controller?(owner) && ActiveSupport::Inflector.camelize(path) + "Controller" == owner
      reject(nil, "expected a controller action")
    end
    method = check_method(owner, false, key, @types[owner], 0, true)
    check_base_action(binding, owner, method) if lineage(owner).last == BASE
    @filters.each_key do |base, callback|
      check_method(owner, false, callback, @types[owner], 0) if lineage(owner).include?(base)
    end
  end

  def register(kind, owner, args)
    @registrations << "v.#{kind}(#{quote(owner)}, #{args})"
  end
end
