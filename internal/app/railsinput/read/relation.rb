class Relation
  include Syntax

  COLUMN = /[a-z_][a-z0-9_]*/
  ORDER = /\A(?:(?i:lower)\((#{COLUMN})\)|(#{COLUMN}))(?:\s+((?i:asc|desc)))?\z/
  COMPARISON = /\A(#{COLUMN})\s*(=|<>|!=|<=|>=|<|>)\s*\?\z/

  def initialize(classes, input, route)
    @classes, @input, @route = classes, input, route
    @conditions, @order, @args = [], [], []
  end

  def compile(node, projection, mapping: nil)
    calls = []
    while node.is_a?(Prism::CallNode)
      calls.unshift(node)
      node = node.receiver
    end
    raise Unsupported, "expected a model relation" unless node.is_a?(Prism::ConstantReadNode) && calls.any?
    model = node.name.to_s
    table, file, scopes = load_table(model)
    if (decl = scopes[calls.first.name.to_s])
      scope(calls.shift, decl, file, model)
    end
    steps(calls)
    select(table, projection, mapping)
  end

  # Only the reader that has checked a RecordNotFound handler may call this.
  def primary_key(call, projection)
    param = single(arguments(call))
    unless call.name == :find && call.call_operator_loc&.slice == "." &&
        call.receiver.is_a?(Prism::ConstantReadNode) && param.is_a?(Prism::CallNode)
      raise Unsupported, "expected a direct primary key lookup"
    end
    @classes.record_not_found!(controller_name)
    table, _, scopes = load_table(call.receiver.name.to_s)
    unless column("id")["kind"] == "integer" && !scopes.key?("find")
      raise Unsupported, "expected an unmodified integer primary key lookup"
    end
    @conditions << predicate("id", param, false)
    @one, @limit = true, 1
    select(table, projection, nil)
  end

  # The association reader has verified a single unscoped integer link.
  # Its owner key is always the first binding, before any child filters.
  def collection(model, link, key, calls, projection)
    table, _, scopes = load_table(model)
    foreign = link.fetch("target_key")
    unless table == link["target_table"] && column(foreign)["kind"] == "integer" && scopes.empty?
      raise Unsupported, "ambiguous collection target"
    end
    @conditions << predicate(foreign, key, false)
    steps(calls)
    select(table, projection, nil)
  end

  private

  def controller_name
    ActiveSupport::Inflector.camelize(@route.fetch("target").split("#").first) + "Controller"
  end

  def load_table(model)
    table = ActiveSupport::Inflector.tableize(model)
    schema = single(Array(@input.dig("records", "tables")).select { |t| t["name"] == table })
    @columns = schema.fetch("columns").to_h { |column| [column.fetch("name"), column] }
    raise Unsupported, "custom primary key or inheritance" if schema["key"] != "id" || @columns.key?("type")
    file, scopes = @classes.model(model, controller_name, reads: Array(@input["associations"]), columns: @columns.keys)
    [table, file, scopes]
  end

  def select(table, projection, mapping)
    fields = project(projection, mapping)
    sql = "SELECT #{fields.map { |field| "[#{field['name']}]" }.join(', ')} FROM [#{table}]"
    sql += " WHERE #{@conditions.join(' AND ')}" unless @conditions.empty?
    sql += " ORDER BY #{@order.join(', ')}" unless @order.empty?
    sql += " LIMIT #{@limit || -1}" if @limit || @offset
    sql += " OFFSET #{@offset}" if @offset
    fields = mapping.keys.zip(fields).map { |key, field| field.merge("name" => key) } if mapping
    { kind: @one ? "one" : "list", sql:, fields:, args: @args }
  end

  def project(options, mapping)
    fields = mapping ? mapping.values.map { |key| column(key) } : @columns.values
    if options.any?
      mode, value = single(options.to_a)
      names = (value.is_a?(Prism::ArrayNode) ? value.elements : [value]).map { |item| name(item) }
      raise Unsupported, "unknown field" unless (names - @columns.keys).empty?
      fields = fields.select { |field| names.include?(field["name"]) == (mode == "only") }
    end
    unless fields.any? && fields.all? { |field| %w[string integer boolean float].include?(field["kind"]) }
      raise Unsupported, "unsupported response columns"
    end
    fields
  end

  def path_key(node)
    key = single(arguments(node))
    unless node.name == :[] && node.receiver.is_a?(Prism::CallNode) && node.receiver.slice == "params" &&
        @route.fetch("path").split("/").include?(":" + name(key))
      raise Unsupported, "expected a captured path parameter"
    end
    name(key)
  end

  # Recheck the selected scope using a smaller grammar than the standalone
  # query reader. Each argument must map to a known column type and path key.
  def scope(call, decl, file, model)
    id = "#{ActiveSupport::Inflector.underscore(model)}_#{call.name}"
    single(Array(@input.dig("queries", "queries")).select { |query|
      query["file"] == file && query["line"] == decl.location.start_line && query["name"] == id
    })
    body = arguments(decl).last
    params = body.parameters&.parameters&.requireds.to_a
    values = arguments(call).map { |value| path_key(value) }
    raise Unsupported, "incorrect scope arguments" unless params.length == values.length
    @bindings = params.map(&:name).zip(values).to_h
    expr = single(statements(body.body))
    calls = []
    while expr.is_a?(Prism::CallNode)
      calls.unshift(expr)
      expr = expr.receiver
    end
    raise Unsupported, "unsupported scope" if expr || calls.empty?
    steps(calls)
    @bindings = nil
  end

  def column(key)
    @columns.fetch(key) { raise Unsupported, "unknown column" }
  end

  def bind(node, type)
    param = if @bindings
      @bindings[node.name] if node.is_a?(Prism::LocalVariableReadNode)
    else
      path_key(node)
    end
    raise Unsupported, "unresolved parameter type" unless param && type
    @args << { name: param, kind: type }
    "?"
  end

  def predicate(key, node, negate)
    kind = column(key).fetch("kind")
    node = node.value if node.is_a?(Prism::ImplicitNode)
    return "[#{key}] IS NULL" if node.is_a?(Prism::NilNode)
    if node.is_a?(Prism::CallNode) || node.is_a?(Prism::LocalVariableReadNode)
      type = { "integer" => "rails_integer", "boolean" => "rails_boolean", "string" => "string" }[kind]
      # Active Record drops negated out-of-range integer conditions.
      raise Unsupported, "negated integer parameter" if negate && kind == "integer"
      return "[#{key}] = #{bind(node, type)}"
    end
    value = literal(node)
    return "[#{key}] = #{value}" if kind == "integer" && value.is_a?(Integer)
    return "[#{key}] = #{value ? 1 : 0}" if kind == "boolean" && [true, false].include?(value)
    if kind == "string" && value.is_a?(String) && !value.match?(/[\x00-\x1f?]/)
      return "[#{key}] = '#{value.gsub("'", "''")}'"
    end
    raise Unsupported, "incompatible predicate value"
  end

  def conditions(args, negate)
    # In SQL fragments Rails binds path parameters without model casts.
    if args.size == 2 && args.first.is_a?(Prism::StringNode) && (match = COMPARISON.match(args.first.unescaped))
      column(match[1])
      return "[#{match[1]}] #{match[2]} #{bind(args.last, "string")}"
    end
    values = pairs(single(args))
    raise Unsupported, "empty conditions" if values.empty?
    values.map { |key, value| predicate(key, value, negate) }.join(" AND ")
  end

  def order(arg)
    if arg.is_a?(Prism::StringNode)
      match = ORDER.match(arg.unescaped)
      raise Unsupported, "unsupported order" unless match
      column(match[1] || match[2])
      expression = match[1] ? "LOWER([#{match[1]}])" : "[#{match[2]}]"
      @order << "#{expression} #{match[3]&.upcase || 'ASC'}"
      return
    end
    entries = arg.is_a?(Prism::SymbolNode) ? { name(arg) => nil } : pairs(arg)
    entries.each do |key, value|
      column(key)
      direction = value ? name(value).upcase : "ASC"
      raise Unsupported, "unsupported order" unless %w[ASC DESC].include?(direction)
      @order << "[#{key}] #{direction}"
    end
  end

  def steps(calls)
    until calls.empty?
      raise Unsupported, "untranslated record method" if @one
      call = calls.shift
      if call.name == :where && arguments(call).empty? && calls.first&.name == :not
        @conditions << "NOT (#{conditions(arguments(calls.shift), true)})"
      else
        step(call)
      end
    end
  end

  def step(call)
    args = arguments(call)
    case call.name
    when :all
      raise Unsupported, "unexpected model arguments" if args.any?
    when :where, :find_by
      @conditions << conditions(args, false)
      if call.name == :find_by
        @one = true
        @limit = 1
      end
    when :order
      raise Unsupported, "missing order" if args.empty?
      args.each { |arg| order(arg) }
    when :limit
      @limit = literal(single(args))
      raise Unsupported, "unsupported limit" unless @limit.is_a?(Integer) && @limit.positive?
    when :offset
      @offset = literal(single(args))
      raise Unsupported, "unsupported offset" unless @offset.is_a?(Integer) && @offset >= 0
    when :first, :take
      raise Unsupported, "expected a single record" unless args.empty?
      @order << "[id] ASC" if call.name == :first && @order.empty?
      @one = true
      @limit = 1
    else raise Unsupported, "untranslated relation"
    end
  end
end
