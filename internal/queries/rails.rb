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

  def initialize(model, fields)
    @table = identifier(ActiveSupport::Inflector.tableize(model))
    @fields = fields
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

  def predicate(args)
    if args.length == 2 && args.first.is_a?(Prism::StringNode) &&
        (match = COMPARISON.match(args.first.unescaped))
      return "#{column(match[1])} #{match[2]} #{value(args.last)}"
    end
    raise Unsupported, "unsupported predicate" unless args.one?
    pairs(args.first).map do |field, node|
      node.is_a?(Prism::NilNode) ? "#{field} IS NULL" : "#{field} = #{value(node)}"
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
    @declarations = Hash.new(0)
  end

  def collect(file, node, model = nil)
    if node.is_a?(Prism::ClassNode)
      model = node
    elsif node.is_a?(Prism::CallNode) && %i[scope default_scope].include?(node.name) &&
        (!node.receiver || node.receiver.is_a?(Prism::SelfNode))
      @scopes << [file, model, node]
      @unsafe[model] = true if node.name == :default_scope
      name = node.arguments&.arguments&.first
      @declarations[[model, name.unescaped]] += 1 if node.name == :scope && name.is_a?(Prism::SymbolNode)
    end
    node.child_nodes.compact.each { |child| collect(file, child, model) }
  end

  def read(files)
    files.each do |file, source|
      result = Prism.parse(source)
      abort "#{file}:#{result.errors.first.location.start_line}: syntax error" unless result.success?
      result.value.statements.body.each do |node|
        if node.is_a?(Prism::ClassNode) && node.constant_path.is_a?(Prism::ConstantReadNode)
          (@classes[node.name] ||= []) << node
        end
        collect(file, node)
      end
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

  def compile(model, call)
    raise Unsupported, "default scope" if call.name == :default_scope
    unless model && @classes[model.name] == [model] && model.body.is_a?(Prism::StatementsNode) &&
        model.body.body.include?(call) && %w[ApplicationRecord ActiveRecord::Base].include?(model.superclass&.slice)
      raise Unsupported, "not a direct model scope"
    end
    base = model.superclass.slice == "ApplicationRecord" ? @classes[:ApplicationRecord].to_a : []
    raise Unsupported, "ambiguous base model" if base.length > 1
    fields = []
    [model, *base].each do |klass|
      raise Unsupported, "default scope" if @unsafe[klass] || @unsafe[nil]
      next unless klass.body
      raise Unsupported, "dynamic model body" unless klass.body.is_a?(Prism::StatementsNode)
      klass.body.body.each do |decl|
        next unless decl.is_a?(Prism::CallNode) || decl.is_a?(Prism::DefNode)
        case decl.name
        when :table_name=, :table_name, :table_name_prefix, :table_name_suffix,
             :table_name_prefix=, :table_name_suffix=, :primary_key=, :primary_key
          raise Unsupported, "custom table mapping"
        when :primary_abstract_class, :abstract_class=
          raise Unsupported, "abstract model" if klass == model
        when :belongs_to, :has_many, :has_one, :enum, :attribute, :alias_attribute, :serialize, :encrypts
          next unless decl.is_a?(Prism::CallNode)
          field = decl.arguments&.arguments&.first
          fields << field.unescaped if field.respond_to?(:unescaped)
        end
      end
    end
    args = call.arguments&.arguments.to_a
    unless !call.block && args.length == 2 && args.first.is_a?(Prism::SymbolNode) &&
        args.first.unescaped.match?(/\A#{Scope::ID}\z/)
      raise Unsupported, "dynamic scope declaration"
    end
    raise Unsupported, "duplicate declaration" if @declarations[[model, args.first.unescaped]] > 1
    name = "#{ActiveSupport::Inflector.underscore(model.name.to_s)}_#{args.first.unescaped}"
    Scope.new(model.name.to_s, fields).compile(args.last).merge(name:)
  end
end

puts JSON.generate(Reader.new.read(JSON.parse(STDIN.read)))
