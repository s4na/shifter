# frozen_string_literal: true

require "json"
require "prism"
require "active_support/inflector"

class Unsupported < StandardError; end

module Syntax
  IDENTIFIER = /\A[a-z_][a-z0-9_]*\z/
  CONSTANT = /\A(?:::)?[A-Z][A-Za-z0-9_]*(?:::[A-Z][A-Za-z0-9_]*)*\z/

  def literal(node)
    case node
    when Prism::SymbolNode, Prism::StringNode then node.unescaped
    else raise Unsupported, "expected a literal name"
    end
  end

  def identifier(value)
    raise Unsupported, "invalid identifier" unless IDENTIFIER.match?(value)
    value
  end

  def hash(node, symbols: false)
    unless (node.is_a?(Prism::KeywordHashNode) || node.is_a?(Prism::HashNode)) && node.elements.any?
      raise Unsupported, "expected a literal nonempty hash"
    end
    node.elements.each_with_object({}) do |entry, pairs|
      unless entry.is_a?(Prism::AssocNode) && (!symbols || entry.key.is_a?(Prism::SymbolNode))
        raise Unsupported, "dynamic hash key"
      end
      name = identifier(literal(entry.key))
      raise Unsupported, "duplicate hash key" if pairs.key?(name)
      pairs[name] = entry.value
    end
  end
end

# Bind the owner's value separately from the association scope. A dynamic
# expression, unsupported order or invalid column rejects the entire read.
class Relation
  include Syntax

  def initialize(table, key, fields, columns)
    @table_columns = columns
    @table, @key, @fields = table, key, fields
    @conditions = ["[#{key}] = ?"]
    @order = []
  end

  def compile(scope, single)
    if scope
      unless scope.is_a?(Prism::LambdaNode) && !scope.parameters &&
          scope.body.is_a?(Prism::StatementsNode) && scope.body.body.one?
        raise Unsupported, "expected a single parameterless lambda"
      end
      relation(scope.body.body.first)
    end
    sql = "SELECT * FROM [#{@table}] WHERE #{@conditions.join(' AND ')}"
    sql += " ORDER BY #{@order.join(', ')}" if @order.any?
    sql += " LIMIT #{single ? 1 : @limit}" if single || @limit
    sql
  end

  private

  def column(name)
    raise Unsupported, "custom attribute" if @fields.include?(name)
    @table_columns.fetch(name) { raise Unsupported, "unknown association column" }
  end

  def condition(name, node)
    raise Unsupported, "scope constrains the join key" if name == @key
    type = column(name)
    return "[#{name}] IS NULL" if node.is_a?(Prism::NilNode)
    value = case node
    when Prism::TrueNode, Prism::FalseNode
      node.is_a?(Prism::TrueNode) ? "1" : "0" if type == "boolean"
    when Prism::IntegerNode
      node.value.to_s if type == "integer" && (-(2**63)...2**63).cover?(node.value)
    when Prism::StringNode
      text = node.unescaped
      "'#{text.gsub("'", "''")}'" if type == "string" && !text.match?(/[\x00-\x1f]/)
    end
    raise Unsupported, "unsupported or mistyped condition" unless value
    "[#{name}] = #{value}"
  end

  def order(arg)
    pairs = arg.is_a?(Prism::SymbolNode) ? { identifier(literal(arg)) => nil } : hash(arg)
    pairs.each do |name, value|
      column(name)
      direction = value ? literal(value).upcase : "ASC"
      raise Unsupported, "unknown order direction" unless %w[ASC DESC].include?(direction)
      @order << "[#{name}] #{direction}"
    end
  end

  def relation(call)
    unless call.is_a?(Prism::CallNode) && !call.block && call.arguments
      raise Unsupported, "unsupported association scope"
    end
    previous = call.receiver
    if call.name == :not
      unless previous.is_a?(Prism::CallNode) && previous.name == :where && !previous.block && !previous.arguments
        raise Unsupported, "expected where.not"
      end
      previous = previous.receiver
    end
    relation(previous) if previous
    args = call.arguments.arguments
    case call.name
    when :where, :not
      raise Unsupported, "expected hash conditions" unless args.one?
      predicates = hash(args.first).map { |k, v| condition(k, v) }.join(" AND ")
      @conditions << (call.name == :not ? "NOT (#{predicates})" : predicates)
    when :order
      args.each { |arg| order(arg) }
    when :limit
      unless args.one? && args.first.is_a?(Prism::IntegerNode) && (1...2**63).cover?(args.first.value)
        raise Unsupported, "expected a positive limit"
      end
      @limit = args.first.value
    else
      raise Unsupported, "unsupported association scope"
    end
  end
end

class Reader
  include Syntax
  INFLECT = ActiveSupport::Inflector
  ASSOCIATIONS = %i[belongs_to has_many has_one has_and_belongs_to_many].freeze
  MAPPING = %i[default_scope default_scopes default_scopes= table_name= table_name_prefix= table_name_suffix=
               primary_key= ignored_columns= only_columns= inheritance_column= query_constraints
               pluralize_table_names=].freeze
  METHODS = %i[table_name table_name_prefix table_name_suffix primary_key ignored_columns only_columns
               inheritance_column columns column_names columns_hash].freeze
  ATTRIBUTES = %i[enum attribute alias_attribute serialize encrypts normalizes store_accessor].freeze

  def initialize(files, tables)
    @tables = Array(tables).to_h { |t| [t.fetch("name"), t] }
    @definitions = Hash.new { |h, k| h[k] = [] }
    @calls = []
    @hazards = {}
    @methods = Hash.new { |h, k| h[k] = [] }
    @attrs = Hash.new { |h, k| h[k] = [] }
    @includes = Hash.new { |h, k| h[k] = [] }
    @prefixes = {}
    @concern_calls = {}
    @concerns = {}
    @declarations = Hash.new(0)
    files.each do |file, source|
      parsed = Prism.parse(source)
      abort "#{file}:#{parsed.errors.first.location.start_line}: syntax error" unless parsed.success?
      parsed.value.statements.body.each { |node| collect(file, node, nil, true) }
    end
  end

  def read
    associations, issues = [], []
    @calls.each do |file, model, node, direct|
      location = { file:, line: node.location.start_line }
      if @concern_calls.key?(node)
        model = concern_owner(model)
      elsif !direct || !model
        raise Unsupported, "expected a direct model declaration"
      end
      raise Unsupported, "association extension" if node.block
      associations << compile(model, node).merge(location)
    rescue Unsupported => error
      issues << location.merge(reason: error.message)
    end
    { associations:, issues: }
  end

  private

  def collect(file, node, model, direct)
    case node
    when Prism::ClassNode, Prism::ModuleNode
      path = node.constant_path.slice
      full = (model && !path.start_with?("::")) ? "#{model}::#{path}" : path.delete_prefix("::")
      @definitions[full] << node
      @hazards[full] = "dynamic declaration" unless direct && CONSTANT.match?(path)
      if node.body.is_a?(Prism::StatementsNode)
        node.body.body.each { |child| collect(file, child, full, true) }
      elsif node.body
        collect(file, node.body, full, false)
      end
      return
    when Prism::AliasMethodNode
      register_method(model, node.new_name)
    when Prism::DefNode
      @methods[model] << node.name.to_s
      @hazards[model] = "custom association macro" if ASSOCIATIONS.include?(node.name)
      if node.name == :table_name_prefix && direct && node.receiver.is_a?(Prism::SelfNode) &&
          @definitions[model].first.is_a?(Prism::ModuleNode) && !node.parameters &&
          node.body.is_a?(Prism::StatementsNode) && node.body.body.one? &&
          node.body.body.first.is_a?(Prism::StringNode) && !@prefixes.key?(model)
        @prefixes[model] = node.body.body.first.unescaped
      elsif (MAPPING + METHODS).include?(node.name)
        @hazards[model] = "custom model mapping"
      end
    when Prism::CallNode
      args = node.arguments&.arguments.to_a
      on_self = !node.receiver || node.receiver.is_a?(Prism::SelfNode)
      if direct && !node.receiver && @definitions[model].first.is_a?(Prism::ModuleNode)
        if node.name == :extend && args.one? && args.first.slice == "ActiveSupport::Concern"
          @concerns[model] = true
        elsif node.name == :included && args.empty? && node.block.is_a?(Prism::BlockNode) &&
            !node.block.parameters && node.block.body.is_a?(Prism::StatementsNode)
          node.block.body.body.each do |child|
            @concern_calls[child] = true if child.is_a?(Prism::CallNode) && !child.receiver
          end
        end
      end
      if ASSOCIATIONS.include?(node.name)
        @calls << [file, model, node, direct && on_self]
        @declarations[[model, literal(args.first)]] += 1 if args.first.is_a?(Prism::SymbolNode)
      elsif MAPPING.include?(node.name)
        owner = node.receiver.is_a?(Prism::ConstantReadNode) ? node.receiver.slice : model
        @hazards[owner] = "default scope or custom model mapping"
      elsif ATTRIBUTES.include?(node.name) && on_self
        fields = case node.name
        when :encrypts, :normalizes then args
        when :store_accessor then args.drop(1)
        else args.take(1)
        end
        fields.reject { |x| x.is_a?(Prism::KeywordHashNode) }.each do |field|
          if field.is_a?(Prism::StringNode) || field.is_a?(Prism::SymbolNode)
            @attrs[model] << literal(field)
          else
            @hazards[model] = "dynamic attribute declaration"
          end
        end
      elsif %i[include prepend].include?(node.name) && on_self
        if (direct || @concern_calls.key?(node)) && node.name == :include && !node.block
          @includes[model].concat(args.map(&:slice))
        else
          @hazards[model] = "dynamic mixin"
        end
      elsif %i[primary_abstract_class abstract_class=].include?(node.name) && model != "ApplicationRecord"
        @hazards[model] = "abstract model"
      elsif %i[attr attr_reader attr_accessor].include?(node.name) && on_self
        # attr also accepts one name and a legacy boolean writer flag.
        args = args.take(1) if node.name == :attr && args.size == 2 &&
          (args.last.is_a?(Prism::TrueNode) || args.last.is_a?(Prism::FalseNode))
        args.each { |field| register_method(model, field) }
      elsif %i[define_method alias_method].include?(node.name) && on_self
        register_method(model, args.first)
      end
    end
    if node.respond_to?(:write_name) && MAPPING.include?(node.write_name)
      @hazards[model] = "custom model mapping"
    end
    node.compact_child_nodes.each { |child| collect(file, child, model, false) }
  end

  def register_method(model, name)
    if name.is_a?(Prism::SymbolNode) || name.is_a?(Prism::StringNode)
      @methods[model] << literal(name)
    elsif !dynamic_writer?(name)
      @hazards[model] = "dynamic method definition"
    end
  end

  # An instance setter cannot replace a reader of a persisted field.
  def dynamic_writer?(name)
    return false unless name.is_a?(Prism::InterpolatedSymbolNode) || name.is_a?(Prism::InterpolatedStringNode)
    name.parts.last.is_a?(Prism::StringNode) && name.parts.last.unescaped.end_with?("=")
  end

  def unique(model)
    nodes = @definitions.fetch(model, [])
    raise Unsupported, "missing or ambiguous model" unless nodes.one?
    reason = @hazards[model] || @hazards[nil]
    raise Unsupported, reason if reason
    nodes.first
  end

  def resolve(model, name)
    raise Unsupported, "dynamic constant" unless CONSTANT.match?(name)
    return name.delete_prefix("::") if name.start_with?("::")
    parts = model.split("::")
    while parts.any?
      candidate = (parts + [name]).join("::")
      return candidate if @definitions.key?(candidate)
      parts.pop
    end
    name
  end

  def check_includes(model, seen)
    return if seen.include?(model)
    seen << model
    @includes[model].each do |name|
      # These framework helpers do not modify relation keys or scopes.
      next if name == "Rails.application.routes.url_helpers"
      mod = resolve(model, name)
      next if %w[ActionText::Attachable ActionView::Helpers::TagHelper].include?(mod) && !@definitions.key?(mod)
      raise Unsupported, "unresolved mixin" unless unique(mod).is_a?(Prism::ModuleNode)
      check_includes(mod, seen)
    end
  end

  # Expand a literal included block only when a single concrete model uses
  # the concern. A module shared by multiple owners has no unique key type.
  def concern_owner(mod)
    raise Unsupported, "not a concern" unless @concerns[mod] && unique(mod).is_a?(Prism::ModuleNode)
    @owners ||= begin
      owners = Hash.new { |h, k| h[k] = [] }
      @definitions.keys.each do |name|
        next unless @definitions[name].first.is_a?(Prism::ClassNode)
        chain = []
        check_includes(name, chain)
        chain.drop(1).each { |included| owners[included] << name }
      rescue Unsupported
        next
      end
      owners
    end
    owners = @owners[mod]
    raise Unsupported, "missing or ambiguous concern owner" unless owners.one?
    owners.first
  end

  def model_info(model)
    node = unique(model)
    raise Unsupported, "unresolved model" unless node.is_a?(Prism::ClassNode)
    chain = []
    check_includes(model, chain)
    case node.superclass&.slice
    when "ApplicationRecord"
      base = unique("ApplicationRecord")
      declarations = base.body.is_a?(Prism::StatementsNode) ? base.body.body : []
      unless base.is_a?(Prism::ClassNode) && base.superclass&.slice == "ActiveRecord::Base" &&
          declarations.one? { |n| n.slice == "primary_abstract_class" || n.slice.match?(/\Aself\.abstract_class\s*=\s*true\z/) }
        raise Unsupported, "unresolved abstract base"
      end
      check_includes("ApplicationRecord", chain)
    when "ActiveRecord::Base"
    else raise Unsupported, "custom model inheritance"
    end
    parts = model.split("::")
    short = parts.pop
    table_name = INFLECT.tableize(short)
    if parts.any?
      parent = parts.join("::")
      outer = unique(parent)
      if outer.is_a?(Prism::ClassNode)
        enclosing, = model_info(parent)
        table_name = "#{INFLECT.singularize(enclosing.fetch("name"))}_#{table_name}"
      else
        prefix = @prefixes.fetch(parent) { raise Unsupported, "unresolved module prefix" }
        table_name = prefix + table_name
      end
    end
    table = @tables.fetch(identifier(table_name)) { raise Unsupported, "missing schema table" }
    columns = table.fetch("columns").to_h { |c| [c.fetch("name"), c.fetch("kind")] }
    raise Unsupported, "possible single-table inheritance" if columns.key?("type")
    [table, columns, chain]
  end

  def options(kind, args)
    opts = args.last.is_a?(Prism::KeywordHashNode) ? hash(args.pop, symbols: true) : {}
    options = %w[class_name primary_key foreign_key]
    non_sql = %w[inverse_of dependent]
    non_sql.concat(%w[optional touch default]) if kind == :belongs_to
    raise Unsupported, "unsupported association option" unless (opts.keys - options - non_sql).empty?
    omitted = opts.keys & non_sql
    omitted.each do |name|
      value = opts.fetch(name)
      case value
      when Prism::TrueNode, Prism::FalseNode, Prism::SymbolNode
      when Prism::LambdaNode
        raise Unsupported, "dynamic option" unless name == "default"
      else raise Unsupported, "dynamic option"
      end
    end
    [opts, omitted]
  end

  # When inverse_of is explicit, Rails can derive the foreign key from
  # the opposite belongs_to rather than from the owner's class name.
  def inverse_key(chain, inverse, owner)
    name = identifier(literal(inverse))
    calls = @calls.select do |_, model, node, direct|
      next unless chain.include?(model) && (direct || @concern_calls.key?(node))
      id = node.arguments&.arguments&.first
      node.name == :belongs_to && id.is_a?(Prism::SymbolNode) && literal(id) == name
    end
    raise Unsupported, "unresolved inverse association" unless calls.one?
    _, model, node, = calls.first
    args = node.arguments.arguments.dup
    opts, = options(:belongs_to, args)
    klass = opts["class_name"] ? literal(opts["class_name"]) : INFLECT.camelize(name)
    unless resolve(model, klass) == owner && !node.block
      raise Unsupported, "incompatible inverse association"
    end
    opts["foreign_key"] ? identifier(literal(opts["foreign_key"])) : "#{name}_id"
  end

  def compile(owner, call)
    kind = call.name
    raise Unsupported, "join table association" if kind == :has_and_belongs_to_many
    args = call.arguments&.arguments.to_a.dup
    opts, omitted = options(kind, args)
    unless (1..2).cover?(args.size) && args.first.is_a?(Prism::SymbolNode)
      raise Unsupported, "expected a named association"
    end
    name = identifier(literal(args.first))
    table, columns, chain = model_info(owner)
    if chain.sum { |c| @declarations[[c, name]] } != 1 || chain.any? { |c| (@methods[c] + @attrs[c]).include?(name) }
      raise Unsupported, "ambiguous association or custom accessor"
    end
    target_name = if opts["class_name"]
      raise Unsupported, "expected a class name string" unless opts["class_name"].is_a?(Prism::StringNode)
      literal(opts["class_name"])
    else
      INFLECT.camelize(kind == :has_many ? INFLECT.singularize(name) : name)
    end
    target, target_columns, target_chain = model_info(resolve(owner, target_name))
    belongs = kind == :belongs_to
    foreign = if opts["foreign_key"]
      identifier(literal(opts["foreign_key"]))
    elsif !belongs && opts["inverse_of"] && !opts["inverse_of"].is_a?(Prism::FalseNode)
      omitted.delete("inverse_of")
      inverse_key(target_chain, opts["inverse_of"], owner)
    else
      belongs ? "#{name}_id" : INFLECT.foreign_key(owner)
    end
    primary = opts["primary_key"] ? identifier(literal(opts["primary_key"])) : (belongs ? target : table).fetch("key")
    owner_key, target_key = belongs ? [foreign, primary] : [primary, foreign]
    key_type = columns[owner_key]
    unless %w[integer string uuid binary].include?(key_type) && target_columns[target_key] == key_type
      raise Unsupported, "missing or incompatible key columns"
    end
    custom = target_chain.flat_map { |c| @attrs[c] + @methods[c] }
    if custom.include?(target_key) || chain.any? { |c| (@attrs[c] + @methods[c]).include?(owner_key) }
      raise Unsupported, "custom key attribute"
    end
    sql = Relation.new(target.fetch("name"), target_key, custom, target_columns).compile(args[1], kind != :has_many)
    { name: "#{owner}##{name}", kind:, owner_table: table.fetch("name"), owner_key:, key_type:,
      target_table: target.fetch("name"), target_key:, sql:, omitted: }
  end
end

puts JSON.generate(Reader.new(*JSON.parse(STDIN.read)).read)
