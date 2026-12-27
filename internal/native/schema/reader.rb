# frozen_string_literal: true

require "json"
require "prism"
require "active_support/inflector"

# Read only literal calls in a schema dump. Never dispatch a method from the
# input or load the application's constants or initializers.
class SchemaReader
  def read(source)
    parsed = Prism.parse(source)
    reject unless parsed.success? && parsed.source.source.encoding == Encoding::UTF_8 && !parsed.data_loc
    nodes = parsed.value.statements.body
    root = nodes.first
    reject unless nodes.one? && call?(root) && root.name == :define &&
                  root.receiver&.slice&.match?(/\AActiveRecord::Schema(?:\[8\.[012]\])?\z/)
    _, opts = unpack(root, 0, [:version])
    reject(root) if opts.key?(:version) && integer(opts[:version]).negative?
    reject(root) unless root.block.is_a?(Prism::BlockNode) && !root.block.parameters
    @tables, @indexes, @keys, @fts5 = {}, [], [], []
    statements(root.block).each { |step| declaration(step) }
    reject(root) if @tables.empty? && @fts5.empty?
    {tables: @tables.values, indexes: @indexes, keys: @keys, fts5: @fts5}
  end

  private

  def reject(node = nil)
    abort("unsupported schema" + (node ? " at line #{node.location.start_line}" : ""))
  end

  def call?(node)
    node.is_a?(Prism::CallNode) && !node.safe_navigation?
  end

  def statements(block)
    return [] unless block.body
    reject(block) unless block.body.is_a?(Prism::StatementsNode)
    block.body.body
  end

  def options(node, allowed)
    node.elements.each_with_object({}) do |entry, opts|
      reject(entry) unless entry.is_a?(Prism::AssocNode) && entry.key.is_a?(Prism::SymbolNode)
      key = allowed.find { |candidate| candidate.to_s == entry.key.unescaped }
      reject(entry) unless key && !opts.key?(key)
      opts[key] = entry.value
    end
  end

  def unpack(call, count, allowed)
    args = call.arguments&.arguments.to_a.dup
    opts = args.last.is_a?(Prism::KeywordHashNode) ? options(args.pop, allowed) : {}
    reject(call) unless args.size == count
    [args, opts]
  end

  def name(node)
    reject(node) unless node.is_a?(Prism::StringNode) || node.is_a?(Prism::SymbolNode)
    value = node.unescaped
    reject(node) unless value.match?(/\A[a-z][a-z0-9_]*\z/) && !value.start_with?("sqlite_")
    value
  end

  def boolean(node, fallback = false)
    return fallback unless node
    return true if node.is_a?(Prism::TrueNode)
    return false if node.is_a?(Prism::FalseNode)
    reject(node)
  end

  def integer(node)
    reject(node) unless node.is_a?(Prism::IntegerNode) && node.value.bit_length <= 63
    node.value
  end

  def declaration(step)
    reject(step) unless call?(step) && !step.receiver
    return table(step) if step.name == :create_table
    reject(step) if step.block
    case step.name
    when :create_virtual_table
      virtual_table(step)
    when :add_index
      args, opts = unpack(step, 2, [:name, :unique])
      index(name(args[0]), args[1], opts)
    when :add_foreign_key
      args, opts = unpack(step, 2, [:column, :primary_key, :on_delete, :on_update, :name])
      foreign_key(name(args[0]), name(args[1]), opts)
    else reject(step)
    end
  end

  def virtual_table(step)
    args, = unpack(step, 3, [])
    table = name(args[0])
    reject(step) if table.bytesize > 64 || %w[rank rowid].include?(table)
    reject(step) unless name(args[1]) == "fts5" && args[2].is_a?(Prism::ArrayNode)
    fields = args[2].elements.dup
    # SQLite's virtual table argument limit reserves six of its default 2000 slots.
    reject(step) if fields.size > 1994
    last = fields.last
    porter = last.is_a?(Prism::StringNode) &&
             %w[tokenize=porter tokenize='porter' tokenize="porter"].include?(last.unescaped)
    fields.pop if porter
    reject(step) if fields.empty?
    columns = fields.map do |node|
      field = name(node)
      reject(node) if field.bytesize > 64 || field == table || %w[id rank rowid].include?(field)
      field
    end
    reject(step) unless columns.uniq.size == columns.size
    @fts5 << {name: table, columns: columns, porter: porter}
  end

  def table(step)
    args, opts = unpack(step, 1, [:id, :force])
    table = name(args.first)
    reject(step) if @tables.key?(table) || table.bytesize > 64
    force = opts[:force]
    boolean(force) unless force.is_a?(Prism::SymbolNode) && force.unescaped == "cascade"
    id = opts[:id]
    primary = !id || (id.is_a?(Prism::SymbolNode) && %w[integer bigint].include?(id.unescaped))
    reject(step) unless primary || id.is_a?(Prism::FalseNode)
    @tables[table] = {name: table, primary: primary, columns: []}
    block = step.block
    reject(step) unless block.is_a?(Prism::BlockNode)
    params = block.parameters
    reject(step) unless params.is_a?(Prism::BlockParametersNode) && params.locals.empty?
    fields = params.parameters&.compact_child_nodes.to_a
    reject(step) unless fields.one? && fields.first.is_a?(Prism::RequiredParameterNode)
    statements(block).each do |col|
      reject(col) unless call?(col) && !col.block && col.receiver.is_a?(Prism::LocalVariableReadNode) &&
                         col.receiver.name == fields.first.name
      member(table, col)
    end
  end

  def member(table, col)
    case col.name
    when :index
      args, opts = unpack(col, 1, [:name, :unique])
      index(table, args.first, opts)
    when :references, :belongs_to
      args, opts = unpack(col, 1, [:null, :foreign_key, :index])
      ref = name(args.first)
      field = "#{ref}_id"
      column(table, field, :integer, opts)
      idx = opts[:index]
      if idx.is_a?(Prism::HashNode)
        add_index(table, [field], options(idx, [:name, :unique]))
      elsif boolean(idx, true)
        add_index(table, [field], {})
      end
      foreign_key(table, ActiveSupport::Inflector.pluralize(ref), {}, field) if boolean(opts[:foreign_key])
    when :timestamps
      _, opts = unpack(col, 0, [:null, :precision])
      %w[created_at updated_at].each { |field| column(table, field, :datetime, opts, false) }
    when :string, :text, :integer, :bigint, :float, :boolean, :datetime, :time, :date, :binary, :json
      args, opts = unpack(col, 1, [:null, :default, :precision, :limit])
      column(table, name(args.first), col.name, opts)
    else reject(col)
    end
  end

  def column(table, field, type, opts, nullable = true)
    out = {name: field, type: type, nullable: boolean(opts[:null], nullable)}
    precision = opts[:precision]
    if type == :datetime
      out[:size] = precision ? integer(precision) : 6 unless precision.is_a?(Prism::NilNode)
      reject(precision) if out[:size] && !(0..6).cover?(out[:size])
    elsif precision
      reject(precision)
    end
    if (limit = opts[:limit])
      reject(limit) unless [:integer, :string].include?(type) && (1..2**31 - 1).cover?(integer(limit))
      out[:size] = integer(limit)
    end
    if (value = opts[:default])
      out[:default] = literal(value)
      out[:explicit_null] = value.is_a?(Prism::NilNode)
      if type == :integer && out[:size] && out[:default].is_a?(Integer)
        reject(value) if out[:default].bit_length >= 8 * out[:size]
      end
    end
    @tables.fetch(table)[:columns] << out
  end

  def literal(node)
    case node
    when Prism::StringNode
      reject(node) unless node.unescaped.valid_encoding? && node.unescaped.encoding == Encoding::UTF_8
      node.unescaped
    when Prism::TrueNode, Prism::FalseNode then boolean(node)
    when Prism::IntegerNode then integer(node)
    when Prism::FloatNode
      reject(node) unless node.value.finite?
      node.value
    when Prism::NilNode then nil
    else reject(node)
    end
  end

  def index(table, arg, opts)
    fields = arg.is_a?(Prism::ArrayNode) ? arg.elements : [arg]
    reject(arg) if fields.empty?
    add_index(table, fields.map { |field| name(field) }, opts)
  end

  def add_index(table, fields, opts)
    reject unless @tables.key?(table)
    label = opts[:name] ? name(opts[:name]) : "index_#{table}_on_#{fields.join('_and_')}"
    reject if label.bytesize > (opts[:name] ? 64 : 62)
    @indexes << {table: table, fields: fields, name: label, unique: boolean(opts[:unique])}
  end

  def foreign_key(table, target, opts, field = nil)
    reject unless @tables.key?(table)
    reject if opts[:primary_key] && name(opts[:primary_key]) != "id"
    field ||= opts[:column] ? name(opts[:column]) : "#{ActiveSupport::Inflector.singularize(target)}_id"
    fk = {table: table, target: target, field: field}
    fk[:name] = name(opts[:name]) if opts[:name]
    [:on_delete, :on_update].each do |action|
      next unless (value = opts[action])
      reject(value) unless value.is_a?(Prism::SymbolNode) && %w[cascade nullify restrict].include?(name(value))
      fk[action] = name(value)
    end
    @keys << fk
  end
end

source, inflections = JSON.parse(STDIN.read)
StaticInflections.read(inflections)
puts JSON.generate(SchemaReader.new.read(source))
