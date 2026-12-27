# frozen_string_literal: true

require "prism"
require "json"
require "active_support/inflector"

class Unsupported < StandardError; end

# Compile a single lambda. Expressions are reconstructed from a small grammar,
# including the two supported string forms. No raw SQL fragments are copied.
class Scope
  ID = /[a-z_][a-z0-9_]*/
  COMPARISON = /\A(#{ID})\s*(=|<>|!=|<=|>=|<|>)\s*\?\z/
  ORDER = /\A(?:(?i:lower)\((#{ID})\)|(#{ID}))(?:\s+((?i:asc|desc)))?\z/

  def initialize(model, fields, normalized, schema)
    @table = identifier(ActiveSupport::Inflector.tableize(model))
    @types = schema.fetch(@table, {})
    @fields = fields
    @normalized = normalized
    @args = []
    @conditions = []
    @order = []
  end

  def compile(body)
    unless body.is_a?(Prism::LambdaNode) && body.body.is_a?(Prism::StatementsNode) && body.body.body.one?
      raise Unsupported, "expected a single lambda expression"
    end
    params = body.parameters&.parameters&.child_nodes.to_a.compact
    @params = params.map do |param|
      raise Unsupported, "expected positional parameters" unless param.is_a?(Prism::RequiredParameterNode)
      identifier(param.name.to_s)
    end
    relation(body.body.body.first)
    raise Unsupported, "unresolved parameter" unless (@params - @args).empty?
    sql = "SELECT * FROM [#{@table}]"
    sql += " WHERE #{@conditions.join(' AND ')}" if @conditions.any?
    sql += " ORDER BY #{@order.join(', ')}" if @order.any?
    { sql:, args: @args, single: false }
  end

  private

  def identifier(value)
    raise Unsupported, "invalid identifier" unless value.match?(/\A#{ID}\z/)
    value
  end

  def column(name)
    raise Unsupported, "model-dependent field" if @fields.include?(name)
    "[#{identifier(name)}]"
  end

  def literal(node)
    unless node.is_a?(Prism::SymbolNode) || node.is_a?(Prism::StringNode)
      raise Unsupported, "expected a literal name"
    end
    node.unescaped
  end

  def pairs(hash)
    unless (hash.is_a?(Prism::KeywordHashNode) || hash.is_a?(Prism::HashNode)) && hash.elements.any?
      raise Unsupported, "expected a nonempty hash"
    end
    entries = hash.elements.map do |pair|
      raise Unsupported, "dynamic hash" unless pair.is_a?(Prism::AssocNode)
      [column(literal(pair.key)), pair.value]
    end
    raise Unsupported, "duplicate keys" unless entries.to_h.size == entries.size
    entries
  end

  def value(node)
    case node
    when Prism::ImplicitNode then value(node.value)
    when Prism::LocalVariableReadNode
      raise Unsupported, "non-parameter reference" unless @params.include?(node.name.to_s)
      @args << node.name.to_s
      "?"
    when Prism::TrueNode then "1"
    when Prism::FalseNode then "0"
    when Prism::IntegerNode
      raise Unsupported, "out of range" unless (-(2**63)...2**63).cover?(node.value)
      node.value.to_s
    when Prism::StringNode
      raise Unsupported, "unsupported string literal" if node.unescaped.match?(/[\x00-\x1f?]/)
      "'#{node.unescaped.gsub("'", "''")}'"
    else
      raise Unsupported, "unsupported predicate value"
    end
  end

  # Hash conditions are serialized by the model. A SQL fragment with a
  # placeholder has no such column-specific casting step.
  def typed_value(field, node)
    node = node.value if node.is_a?(Prism::ImplicitNode)
    kind = case node
    when Prism::IntegerNode then "integer"
    when Prism::StringNode then "string"
    when Prism::TrueNode, Prism::FalseNode then "boolean"
    end
    if kind && @types[field[1...-1]] != kind
      raise Unsupported, "literal requires a matching column type in db/schema.rb"
    end
    value(node)
  end

  def predicate(args)
    if args.length == 2 && args.first.is_a?(Prism::StringNode) &&
        (match = COMPARISON.match(args.first.unescaped))
      return "#{column(match[1])} #{match[2]} #{value(args.last)}"
    end
    raise Unsupported, "unsupported predicate" unless args.one?
    pairs(args.first).map do |field, node|
      # Normalizers transform hash values, not SQL ordering of stored data.
      raise Unsupported, "normalized attribute" if @normalized.include?(field[1...-1])
      node.is_a?(Prism::NilNode) ? "#{field} IS NULL" : "#{field} = #{typed_value(field, node)}"
    end.join(" AND ")
  end

  def order(node)
    case node
    when Prism::SymbolNode
      @order << "#{column(literal(node))} ASC"
    when Prism::StringNode
      match = ORDER.match(node.unescaped)
      raise Unsupported, "unsupported ordering" unless match
      field = match[1] ? "LOWER(#{column(match[1])})" : column(match[2])
      @order << "#{field} #{match[3]&.upcase || 'ASC'}"
    else
      pairs(node).each do |field, direction|
        dir = literal(direction).upcase
        raise Unsupported, "unsupported direction" unless %w[ASC DESC].include?(dir)
        @order << "#{field} #{dir}"
      end
    end
  end

  def relation(call)
    unless call.is_a?(Prism::CallNode) && !call.block && call.arguments
      raise Unsupported, "unsupported relation"
    end
    parent = call.receiver
    if call.name == :not
      unless parent.is_a?(Prism::CallNode) && parent.name == :where && !parent.arguments && !parent.block
        raise Unsupported, "expected where.not"
      end
      parent = parent.receiver
    end
    relation(parent) if parent
    args = call.arguments.arguments
    case call.name
    when :where then @conditions << predicate(args)
    when :not then @conditions << "NOT (#{predicate(args)})"
    when :order then args.each { |arg| order(arg) }
    else raise Unsupported, "unsupported relation"
    end
  end
end

class Reader
  # Record declarations outside the supported class shape as gaps too.
  def initialize
    @classes = {}
    @scopes = []
    @unsafe = {}
    @abstract = {}
    @fields = Hash.new { |h, model| h[model] = [] }
    @normalized = Hash.new { |h, model| h[model] = [] }
    @declarations = Hash.new(0)
  end

  def collect(file, node, model = nil, context = :top)
    if node.is_a?(Prism::ClassNode)
      model = node
      # Count conditional and root-qualified reopenings too. A namespaced
      # constant with the same short name is a different class.
      path = node.constant_path
      if (path.is_a?(Prism::ConstantReadNode) && context != :namespace) ||
          (path.is_a?(Prism::ConstantPathNode) && !path.parent)
        (@classes[node.name] ||= []) << node
        @unsafe[model] = "not a top-level class" unless context == :top
      end
      context = :namespace
    elsif node.is_a?(Prism::ModuleNode)
      context = :namespace
    elsif node.is_a?(Prism::CallNode) && %i[scope default_scope].include?(node.name) &&
        (!node.receiver || node.receiver.is_a?(Prism::SelfNode))
      @scopes << [file, model, node]
      @unsafe[model] = "default scope" if node.name == :default_scope
      name = node.arguments&.arguments&.first
      @declarations[[model, name.unescaped]] += 1 if node.name == :scope && name.is_a?(Prism::SymbolNode)
    elsif model && (node.is_a?(Prism::CallNode) || node.is_a?(Prism::DefNode) || node.respond_to?(:write_name))
      # Conditional assignments and methods in a singleton class can also
      # change the relation inherited by all subclasses.
      case node.respond_to?(:write_name) ? node.write_name : node.name
      when :ignored_columns, :ignored_columns=, :only_columns, :only_columns=,
           :enumerate_columns_in_select_statements, :enumerate_columns_in_select_statements=,
           :column_names, :columns, :columns_hash
        @unsafe[model] = "custom column projection"
      when :default_scope, :default_scopes, :default_scopes=
        @unsafe[model] = "default scope"
      when :table_name=, :table_name_prefix=, :table_name_suffix=, :pluralize_table_names=, :primary_key=
        @unsafe[model] = "custom table mapping"
      when :table_name, :table_name_prefix, :table_name_suffix, :primary_key
        if node.is_a?(Prism::DefNode) || (model.body.is_a?(Prism::StatementsNode) && model.body.body.include?(node))
          @unsafe[model] = "custom table mapping"
        end
      when :belongs_to, :has_many, :has_one, :has_and_belongs_to_many, :enum, :attribute,
           :alias_attribute, :serialize, :encrypts, :normalizes, :store_accessor
        collect_fields(model, node) if node.is_a?(Prism::CallNode)
      when :primary_abstract_class, :abstract_class=
        (@abstract[model] ||= []) << node
      end
    end
    context = :nested if context == :top
    node.child_nodes.compact.each { |child| collect(file, child, model, context) }
  end

  def read(files, schema)
    @schema = schema
    files.each do |file, source|
      result = Prism.parse(source)
      abort "#{file}:#{result.errors.first.location.start_line}: syntax error" unless result.success?
      result.value.statements.body.each { |node| collect(file, node) }
    end
    queries = []
    issues = []
    @scopes.each do |file, model, call|
      location = { file:, line: call.location.start_line }
      queries << compile(model, call).merge(location)
    rescue Unsupported => error
      issues << location.merge(reason: error.message)
    end
    { queries:, issues: }
  end

  private

  # A declaration in a branch or block can still change the meaning of
  # where/order. Collect names before compiling any scope, including inherited ones.
  def collect_fields(model, node)
    args = node.arguments&.arguments.to_a
    fields = case node.name
    when :encrypts, :normalizes then args.reject { |arg| arg.is_a?(Prism::KeywordHashNode) }
    when :store_accessor then args.drop(1)
    else args.take(1)
    end
    if fields.empty? || fields.any? { |field| !field.is_a?(Prism::SymbolNode) && !field.is_a?(Prism::StringNode) }
      @unsafe[model] = "dynamic field declaration"
    else
      target = node.name == :normalizes ? @normalized : @fields
      target[model].concat(fields.map(&:unescaped))
    end
  end

  def model_chain(model)
    return [model] if model.superclass.slice == "ActiveRecord::Base"
    base = @classes[:ApplicationRecord]
    unless base&.one? && base.first.superclass&.slice == "ActiveRecord::Base"
      raise Unsupported, "unresolved ApplicationRecord ancestry"
    end
    [model, base.first]
  end

  # A concrete parent can cause Active Record to use its table for the child.
  def abstract_base?(klass)
    declarations = @abstract[klass]
    return false unless declarations&.one?
    node = declarations.first
    return false unless klass.body.body.include?(node) && node.is_a?(Prism::CallNode) && !node.block
    return false if node.receiver && !node.receiver.is_a?(Prism::SelfNode)
    args = node.arguments&.arguments.to_a
    node.name == :primary_abstract_class ? args.empty? : args.one? && args.first.is_a?(Prism::TrueNode)
  end

  def compile(model, call)
    raise Unsupported, "default scope" if call.name == :default_scope
    unless model && @classes[model.name] == [model] && model.body.is_a?(Prism::StatementsNode) &&
        model.body.body.include?(call) && %w[ApplicationRecord ActiveRecord::Base].include?(model.superclass&.slice)
      raise Unsupported, "not a direct model scope"
    end
    fields = []
    normalized = []
    model_chain(model).each do |klass|
      reason = @unsafe[klass] || @unsafe[nil]
      raise Unsupported, reason if reason
      raise Unsupported, "dynamic model body" unless klass.body.is_a?(Prism::StatementsNode)
      if klass == model
        raise Unsupported, "abstract model" if @abstract[klass]
      elsif !abstract_base?(klass)
        raise Unsupported, "expected abstract ApplicationRecord"
      end
      fields.concat(@fields[klass])
      normalized.concat(@normalized[klass])
    end
    args = call.arguments&.arguments.to_a
    unless !call.block && args.length == 2 && args.first.is_a?(Prism::SymbolNode) &&
        args.first.unescaped.match?(/\A#{Scope::ID}\z/)
      raise Unsupported, "dynamic scope declaration"
    end
    raise Unsupported, "duplicate declaration" if @declarations[[model, args.first.unescaped]] > 1
    name = "#{ActiveSupport::Inflector.underscore(model.name.to_s)}_#{args.first.unescaped}"
    Scope.new(model.name.to_s, fields, normalized, @schema).compile(args.last).merge(name:)
  end
end

puts JSON.generate(Reader.new.read(*JSON.parse(STDIN.read)))
