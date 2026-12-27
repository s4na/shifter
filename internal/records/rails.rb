# frozen_string_literal: true

require "prism"
require "json"

# Read the dump, never invoke the schema DSL or evaluate defaults.
class SchemaReader
  class Unsupported < StandardError; end

  TABLE_OPTIONS = %i[id primary_key force comment charset collation default limit].freeze
  COLUMN_OPTIONS = %i[null primary_key comment default limit size precision collation index].freeze
  KINDS = %w[integer string float boolean datetime date binary json uuid].freeze
  ALIASES = { "primary_key" => "integer", "bigint" => "integer", "text" => "string",
              "timestamp" => "datetime", "blob" => "binary", "jsonb" => "json" }.freeze

  def read(program)
    calls = program.statements.body
    schema = calls.first
    unless calls.one? && schema.is_a?(Prism::CallNode) && schema.name == :define &&
        schema.receiver&.slice&.match?(/\AActiveRecord::Schema(?:\[\d+(?:\.\d+)?\])?\z/) &&
        schema.block.is_a?(Prism::BlockNode) && !schema.block.parameters &&
        schema.block.body.is_a?(Prism::StatementsNode)
      abort "expected an ActiveRecord::Schema.define block"
    end
    tables = {}
    issues = []
    seen = {}
    schema.block.body.body.each do |call|
      @line = call.location.start_line
      unless call.is_a?(Prism::CallNode) && !call.receiver
        raise Unsupported, "dynamic schema statement"
      end
      next if %i[add_foreign_key add_index add_check_constraint enable_extension].include?(call.name)
      raise Unsupported, "unsupported schema statement" unless call.name == :create_table

      args, options = arguments(call, TABLE_OPTIONS)
      raise Unsupported, "expected a single table name" unless args.one?
      name = args.first
      if seen[name]
        tables.delete(name)
        raise Unsupported, "duplicate table"
      end
      seen[name] = true
      tables[name] = table(name, options, call.block)
    rescue Unsupported => error
      issues << { line: @line, reason: error.message }
    end
    { tables: tables.values, issues: }
  end

  private

  def identifier(node)
    unless (node.is_a?(Prism::StringNode) || node.is_a?(Prism::SymbolNode)) &&
        node.unescaped.match?(/\A[a-z_][a-z0-9_]*\z/)
      raise Unsupported, "expected a literal identifier"
    end
    node.unescaped
  end

  # An ignored index or default must not conceal another column declaration.
  # A lambda is data here. Its body is never visited or run.
  def static?(node)
    case node
    when Prism::ArrayNode, Prism::HashNode, Prism::KeywordHashNode, Prism::AssocNode
      node.child_nodes.compact.all? { |child| static?(child) }
    when Prism::StringNode, Prism::SymbolNode, Prism::IntegerNode, Prism::FloatNode,
         Prism::TrueNode, Prism::FalseNode, Prism::NilNode, Prism::LambdaNode
      true
    else
      false
    end
  end

  def options(hash, allowed)
    hash.elements.to_h do |pair|
      unless pair.is_a?(Prism::AssocNode) && pair.key.is_a?(Prism::SymbolNode)
        raise Unsupported, "dynamic options"
      end
      key = pair.key.unescaped.to_sym
      raise Unsupported, "unsupported option" unless allowed.include?(key)
      raise Unsupported, "dynamic option value" unless static?(pair.value)
      [key, pair.value]
    end
  end

  def arguments(call, allowed)
    args = call.arguments&.arguments.to_a.dup
    opts = args.last.is_a?(Prism::KeywordHashNode) ? options(args.pop, allowed) : {}
    [args.map { |arg| identifier(arg) }, opts]
  end

  def flag(node, fallback)
    case node
    when nil then fallback
    when Prism::TrueNode then true
    when Prism::FalseNode then false
    else raise Unsupported, "expected a literal boolean"
    end
  end

  def table(name, opts, block)
    unless block.is_a?(Prism::BlockNode) && block.parameters.is_a?(Prism::BlockParametersNode) &&
        block.parameters.parameters&.child_nodes&.compact&.one? &&
        (param = block.parameters.parameters.requireds.first).is_a?(Prism::RequiredParameterNode) &&
        (block.body.nil? || block.body.is_a?(Prism::StatementsNode))
      raise Unsupported, "expected a static table block"
    end
    @key = nil
    @columns = {}
    @defaults = []
    id = opts[:id]
    if id.is_a?(Prism::HashNode)
      id = options(id, %i[type default limit])[:type]
    end
    unless id.is_a?(Prism::FalseNode)
      key = opts[:primary_key] ? identifier(opts[:primary_key]) : "id"
      add(key, id ? identifier(id) : "integer", true, false)
    end
    block.body&.body&.each do |column|
      @line = column.location.start_line
      unless column.is_a?(Prism::CallNode) && !column.block &&
          column.receiver.is_a?(Prism::LocalVariableReadNode) && column.receiver.name == param.name
        raise Unsupported, "dynamic column declaration"
      end
      read_column(column)
    end
    @line = block.location.start_line
    raise Unsupported, "missing single primary key" unless @key
    result = { name:, key: @key, columns: @columns.values }
    result[:defaults] = @defaults unless @defaults.empty?
    result
  end

  def read_column(call)
    if %i[index foreign_key check_constraint].include?(call.name)
      raise Unsupported, "dynamic constraint" unless call.arguments&.arguments&.all? { |arg| static?(arg) }
      return
    end

    names, opts = arguments(call, COLUMN_OPTIONS)
    null = flag(opts[:null], call.name != :timestamps)
    primary = flag(opts[:primary_key], false)
    type = call.name.to_s
    case call.name
    when :column
      raise Unsupported, "expected column name and type" unless names.size == 2
      type = names.pop
    when :primary_key
      raise Unsupported, "expected primary key name and optional type" unless (1..2).cover?(names.size)
      type = names.pop if names.size == 2
      primary = true
    when :timestamps
      raise Unsupported, "unexpected timestamps arguments" unless names.empty?
      names = %w[created_at updated_at]
      type = "datetime"
    end
    raise Unsupported, "missing column name" if names.empty?
    @defaults.concat(names) if opts.key?(:default)
    names.each { |name| add(name, type, primary || type == "primary_key", null) }
  end

  def add(name, type, primary, null)
    kind = ALIASES.fetch(type, type)
    raise Unsupported, "unsupported column type" unless KINDS.include?(kind)
    raise Unsupported, "duplicate column" if @columns.key?(name)
    if primary
      raise Unsupported, "multiple primary keys" if @key
      @key = name
    end
    @columns[name] = { name:, kind:, nullable: !primary && null }
  end
end

result = Prism.parse(STDIN.read)
abort "schema:#{result.errors.first.location.start_line}: syntax error" unless result.success?
puts JSON.generate(SchemaReader.new.read(result.value))
