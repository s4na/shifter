# frozen_string_literal: true

require "json"
require "prism"
require "action_controller"
require "active_support/inflector"

class Unsupported < StandardError; end

# Only inspect the AST. Class names and call expressions must never be
# resolved against the application's Ruby environment.
module Syntax
  def statements(body)
    return [] unless body
    raise Unsupported, "unsupported control flow" unless body.is_a?(Prism::StatementsNode)
    body.body
  end

  def single(nodes)
    raise Unsupported, "expected one expression" unless nodes.one?
    nodes.first
  end

  def arguments(call)
    raise Unsupported, "expected a direct call" unless call.is_a?(Prism::CallNode) && !call.block
    call.arguments&.arguments.to_a
  end

  def name(node)
    raise Unsupported, "expected a literal name" unless node.is_a?(Prism::SymbolNode) || node.is_a?(Prism::StringNode)
    node.unescaped
  end

  def pairs(node, options: false)
    unless node.is_a?(Prism::HashNode) || node.is_a?(Prism::KeywordHashNode)
      raise Unsupported, "expected a literal hash"
    end
    node.elements.each_with_object({}) do |entry, hash|
      unless entry.is_a?(Prism::AssocNode) && (!options || entry.key.is_a?(Prism::SymbolNode))
        raise Unsupported, "dynamic options"
      end
      key = name(entry.key)
      raise Unsupported, "duplicate key" if hash.key?(key)
      hash[key] = entry.value
    end
  end

  def local?(node, assignment)
    read = assignment.is_a?(Prism::LocalVariableWriteNode) ? Prism::LocalVariableReadNode : Prism::InstanceVariableReadNode
    node.is_a?(read) && node.name == assignment.name
  end

  def status(node)
    return 200 unless node
    code = case node
    when Prism::IntegerNode then node.value
    when Prism::SymbolNode then Rack::Utils::SYMBOL_TO_STATUS_CODE[node.unescaped.to_sym]
    end
    raise Unsupported, "unsupported HTTP status" unless code && (200..599).cover?(code)
    code
  end

  def literal(node)
    case node
    when Prism::StringNode, Prism::SymbolNode then node.unescaped
    when Prism::TrueNode then true
    when Prism::FalseNode then false
    when Prism::NilNode then nil
    when Prism::IntegerNode
      raise Unsupported, "out of range integer" unless (-(2**63)...2**63).cover?(node.value)
      node.value
    when Prism::FloatNode
      raise Unsupported, "nonfinite number" unless node.value.finite?
      node.value
    when Prism::ArrayNode then node.elements.map { |item| literal(item) }
    when Prism::HashNode then pairs(node).transform_values { |item| literal(item) }
    else raise Unsupported, "dynamic response value"
    end
  end
end

class Declarations
  include Syntax

  def initialize(files)
    @classes = Hash.new { |h, key| h[key] = [] }
    @dynamic = {}
    @reopened = {}
    files.each do |file, source|
      parsed = Prism.parse(source)
      abort "#{file}:#{parsed.errors.first.location.start_line}: syntax error" unless parsed.success?
      index(file, parsed.value.statements, "")
    end
  end

  # A top-level effect or a dynamic class declaration can install actions,
  # callbacks or a second definition that is invisible in a method body.
  def index(file, body, prefix)
    statements(body).each do |node|
      case node
      when Prism::ClassNode, Prism::ModuleNode
        path = node.constant_path.slice
        qualified = path.start_with?("::") ? path.delete_prefix("::") : prefix + path
        if node.is_a?(Prism::ModuleNode)
          index(file, node.body, qualified + "::")
        else
          @classes[qualified] << [file, node]
          # A class body runs immediately and can reopen a different class
          # or install callbacks there. Method bodies are not initializers.
          statements(node.body).each do |decl|
            mark_constants(decl, qualified + "::") unless decl.is_a?(Prism::DefNode)
          end
        end
      else
        @dynamic[file] = true
        mark_constants(node, prefix)
      end
    end
  rescue Unsupported
    @dynamic[file] = true
    mark_constants(body, prefix)
  end

  # An initializer in another source file can reopen an existing class,
  # including via a conditional declaration or an explicit receiver.
  def mark_constants(node, prefix)
    case node
    when Prism::ConstantReadNode, Prism::ConstantPathNode
      path = node.slice.delete_prefix("::")
      @reopened[path] = @reopened[prefix + path] = true
    when Prism::ConstantWriteNode
      @reopened[prefix + node.name.to_s] = true
    end
    node.compact_child_nodes.each { |child| mark_constants(child, prefix) }
  end

  def fetch(key)
    declarations = @classes[key]
    raise Unsupported, "missing or ambiguous class declaration" unless declarations.one? && !@reopened[key]
    file, node = declarations.first
    raise Unsupported, "dynamic file context" if @dynamic[file]
    [file, node]
  end

  def controller(path, action, writing:)
    qualified = ActiveSupport::Inflector.camelize(path) + "Controller"
    file, klass = fetch(qualified)
    parent = klass.superclass&.slice
    if parent == "ApplicationController"
      unshadowed(qualified, parent)
      _, base = fetch("ApplicationController")
      raise Unsupported, "untranslated controller inheritance" unless statements(base.body).empty?
      parent = base.superclass&.slice
    end
    unless %w[ActionController::API ActionController::Base].include?(parent)
      raise Unsupported, "untranslated controller inheritance"
    end
    framework = parent == "ActionController::API" ? ActionController::API : ActionController::Base
    if writing
      raise Unsupported, "expected API controller without browser callbacks" unless parent == "ActionController::API"
      unshadowed(qualified, parent)
      [parent, "ActiveRecord::Base"].each do |base|
        raise Unsupported, "overridden framework class" if @classes.key?(base) || @reopened.key?(base)
      end
    end
    methods, helpers = {}, {}
    visible = methods
    statements(klass.body).each do |decl|
      destination = visible
      if decl.is_a?(Prism::CallNode) && !decl.receiver && decl.name == :private
        args = arguments(decl)
        if args.empty?
          visible = helpers
          next
        end
        # A "private def" affects only the method passed to private.
        decl = single(args)
        destination = helpers
      end
      unless decl.is_a?(Prism::DefNode) && !decl.receiver &&
          !framework.method_defined?(decl.name) && !framework.private_method_defined?(decl.name) &&
          !methods.key?(decl.name) && !helpers.key?(decl.name)
        raise Unsupported, "controller callback, framework override or dynamic declaration"
      end
      destination[decl.name] = decl
    end
    selected = methods.fetch(action.to_sym) { raise Unsupported, "missing public action" }
    raise Unsupported, "action with parameters" if selected.parameters
    [file, selected, helpers]
  end

  def unshadowed(controller, key)
    nesting = controller.split("::")
    until nesting.empty?
      name = (nesting + [key]).join("::")
      raise Unsupported, "ambiguous constant lookup" if @classes.key?(name) || @reopened.key?(name)
      nesting.pop
    end
  end

  def model(key, controller)
    unshadowed(controller, key)
    file, klass = fetch(key)
    case klass.superclass&.slice
    when "ApplicationRecord"
      _, base = fetch("ApplicationRecord")
      abstract = single(statements(base.body))
      unless base.superclass&.slice == "ActiveRecord::Base" &&
          (abstract.slice == "primary_abstract_class" || abstract.slice.match?(/\Aself\.abstract_class\s*=\s*true\z/))
        raise Unsupported, "untranslated model inheritance"
      end
    when "ActiveRecord::Base"
    else raise Unsupported, "untranslated model inheritance"
    end
    # Even a read can run callbacks or use custom JSON serialization.
    scopes = {}
    statements(klass.body).each do |decl|
      args = arguments(decl)
      unless decl.name == :scope && !decl.receiver && args.length == 2 &&
          args.first.is_a?(Prism::SymbolNode) && args.last.is_a?(Prism::LambdaNode)
        raise Unsupported, "model callback, custom mapping or dynamic declaration"
      end
      key = args.first.unescaped
      raise Unsupported, "ambiguous scope" if scopes.key?(key)
      scopes[key] = decl
    end
    [file, scopes]
  end
end

class Relation
  include Syntax

  COLUMN = /[a-z_][a-z0-9_]*/
  ORDER = /\A(?:(?i:lower)\((#{COLUMN})\)|(#{COLUMN}))(?:\s+((?i:asc|desc)))?\z/
  COMPARISON = /\A(#{COLUMN})\s*(=|<>|!=|<=|>=|<|>)\s*\?\z/

  def initialize(classes, input, route)
    @classes, @input, @route = classes, input, route
    @conditions, @order, @args = [], [], []
  end

  def compile(node, projection)
    calls = []
    while node.is_a?(Prism::CallNode)
      calls.unshift(node)
      node = node.receiver
    end
    raise Unsupported, "expected a model relation" unless node.is_a?(Prism::ConstantReadNode) && calls.any?
    model = node.name.to_s
    controller = ActiveSupport::Inflector.camelize(@route.fetch("target").split("#").first) + "Controller"
    file, scopes = @classes.model(model, controller)
    table = ActiveSupport::Inflector.tableize(model)
    schema = single(Array(@input.dig("records", "tables")).select { |t| t["name"] == table })
    @columns = schema.fetch("columns").to_h { |column| [column.fetch("name"), column] }
    raise Unsupported, "custom primary key or inheritance" if schema["key"] != "id" || @columns.key?("type")
    if (decl = scopes[calls.first.name.to_s])
      scope(calls.shift, decl, file, model)
    end
    steps(calls)
    fields = project(projection)
    sql = "SELECT #{fields.map { |field| "[#{field['name']}]" }.join(', ')} FROM [#{table}]"
    sql += " WHERE #{@conditions.join(' AND ')}" unless @conditions.empty?
    sql += " ORDER BY #{@order.join(', ')}" unless @order.empty?
    sql += " LIMIT #{@limit || -1}" if @limit || @offset
    sql += " OFFSET #{@offset}" if @offset
    { kind: @one ? "one" : "list", sql:, fields:, args: @args }
  end

  private

  def project(options)
    fields = @columns.values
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

# Match all the effects of a single write. Never infer a write from a routed
# action name, a filter declaration or a model call in isolation.
class RecordWrite
  include Syntax

  RESERVED = %w[type lock_version created_at created_on updated_at updated_on].freeze
  IDENTIFIER = /\A[a-z_][a-z_0-9]*\z/

  def initialize(classes, input, route, file, helpers)
    @classes, @input, @route, @file, @helpers = classes, input, route, file, helpers
    @controller, @method = route.fetch("target").split("#", 2)
    @verb = route.fetch("method")
  end

  def compile(nodes)
    code, record = response(nodes.last)
    call, lookup = operation(nodes[0...-1], record)
    args = arguments(call)
    if @verb == "POST"
      raise Unsupported, "expected create!" unless call.name == :create!
      schema = table(call.receiver)
      write = { action: "create" }
    else
      lookup ||= call.receiver
      parameter = single(arguments(lookup))
      raise Unsupported, "expected find by primary key" unless lookup.name == :find
      schema = table(lookup.receiver)
      path_key = path(parameter)
      if @verb == "DELETE"
        unless %i[destroy destroy!].include?(call.name) && args.empty? && !record
          raise Unsupported, "expected destroy and head :no_content"
        end
        write = { action: "destroy", path_key: }
      else
        raise Unsupported, "expected update!" unless %w[PATCH PUT].include?(@verb) && call.name == :update!
        write = { action: "update", path_key: }
      end
    end
    fields = schema.fetch("columns")
    write[:table] = schema.fetch("name")
    write[:record] = true if record
    write[:filter] = filter(single(args), fields) unless @verb == "DELETE"
    { kind: "write", status: code, fields:, write:, content_type: record ? "application/json; charset=utf-8" : "" }
  end

  private

  def response(call)
    args = single(arguments(call))
    raise Unsupported, "expected a controller response" if call.receiver
    return [204, nil] if call.name == :head && status(args) == 204
    raise Unsupported, "expected head :no_content or render json" unless call.name == :render
    options = pairs(args, options: true)
    code = status(options.delete("status"))
    record = options.delete("json")
    unless record && options.empty? && (200..299).cover?(code) && ![204, 205].include?(code)
      raise Unsupported, "expected a record JSON response"
    end
    [code, record]
  end

  # Preserve the receiver through a local or instance variable assignment.
  # A response can only serialize that exact record or an inline create!.
  def operation(steps, record)
    return [record, nil] if steps.empty? && record && @verb == "POST"
    assigned = steps.first
    if assigned.is_a?(Prism::InstanceVariableWriteNode)
      unless assigned.name.to_s.match?(/\A@[a-z][a-z_0-9]*\z/) && !%i[@params @request @response].include?(assigned.name)
        raise Unsupported, "controller state assignment"
      end
    elsif !assigned.is_a?(Prism::LocalVariableWriteNode)
      raise Unsupported, "expected the written record" if record
      return [single(steps), nil]
    end
    raise Unsupported, "expected the written record" if record && !local?(record, assigned)
    return [single(steps).value, nil] if @verb == "POST"
    unless steps.length == 2 && steps.last.is_a?(Prism::CallNode) && local?(steps.last.receiver, assigned)
      raise Unsupported, "expected lookup before write"
    end
    [steps.last, assigned.value]
  end

  def table(node)
    raise Unsupported, "expected a direct model" unless node.is_a?(Prism::ConstantReadNode)
    model = node.name.to_s
    _, scopes = @classes.model(model, ActiveSupport::Inflector.camelize(@controller) + "Controller")
    raise Unsupported, "overridden model operation" if (scopes.keys & %w[create! find]).any?
    table = ActiveSupport::Inflector.tableize(model)
    schema = single(Array(@input.dig("records", "tables")).select { |t| t["name"] == table })
    fields = schema.fetch("columns")
    require "active_record"
    plain = fields.all? do |field|
      key = field.fetch("name")
      %w[string integer boolean float].include?(field["kind"]) && !RESERVED.include?(key) &&
        !ActiveRecord::Base.dangerous_attribute_method?(key)
    end
    unless plain && schema["key"] == "id" && fields.any? { |f| f["name"] == "id" && f["kind"] == "integer" }
      raise Unsupported, "expected plain writable columns and integer primary key"
    end
    schema
  end

  def path(parameter)
    key = name(single(arguments(parameter)))
    unless parameter.name == :[] && params?(parameter.receiver) && key.match?(IDENTIFIER) &&
        @route.fetch("path").split("/").include?(":" + key)
      raise Unsupported, "expected a captured primary key"
    end
    key
  end

  def params?(node)
    node.is_a?(Prism::CallNode) && node.name == :params && !node.receiver && arguments(node).empty?
  end

  def filter(expr, fields)
    args = arguments(expr)
    method = @method
    unless expr.receiver
      helper = @helpers[expr.name]
      raise Unsupported, "expected a private parameter helper" unless helper && !helper.parameters && args.empty?
      method = helper.name.to_s
      expr = single(statements(helper.body))
      args = arguments(expr)
    end
    # Match the expression itself, not just its line number. This also
    # rejects a filter report from a different revision of the controller.
    spec = single(Array(@input.dig("params", "filters")).select { |item|
      item["file"] == @file && item["line"] == expr.location.start_line && item["method"] == method
    })
    if expr.name == :expect && params?(expr.receiver)
      key, list = single(pairs(single(args)).to_a)
      rule = single(spec.fetch("fields"))
      unless spec["mode"] == "expect" && rule["kind"] == "object" && rule["key"] == key && list.is_a?(Prism::ArrayNode)
        raise Unsupported, "expected one required parameter object"
      end
      allowed = rule.fetch("fields")
      keys = list.elements.map { |node| name(node) }
    elsif expr.name == :permit && expr.receiver.is_a?(Prism::CallNode) &&
        expr.receiver.name == :require && params?(expr.receiver.receiver)
      key = name(single(arguments(expr.receiver)))
      unless spec["mode"] == "require_permit" && spec["root"] == key
        raise Unsupported, "expected matching required object"
      end
      allowed = spec.fetch("fields")
      keys = args.map { |node| name(node) }
    else
      raise Unsupported, "expected require and permit or expect"
    end
    if !key.match?(IDENTIFIER) || %w[controller action format].include?(key) || @route.dig("defaults", key) ||
        @route.fetch("path").split("/").intersect?([":" + key, "*" + key])
      raise Unsupported, "ambiguous parameter root"
    end
    columns = fields.map { |field| field.fetch("name") } - ["id"]
    unless keys.any? && allowed.all? { |f| f["kind"] == "scalar" } &&
        keys == allowed.map { |f| f.fetch("key") } && (keys - columns).empty?
      raise Unsupported, "expected scalar attributes on the written table"
    end
    spec
  end
end

class Actions
  include Syntax

  def initialize(input, files)
    @input = input
    @classes = Declarations.new(files)
  end

  def read
    endpoints, issues = [], []
    Array(@input.dig("routes", "routes")).each do |route|
      file, line = route.values_at("file", "line")
      @route = route
      writing = %w[POST PUT PATCH DELETE].include?(route["method"])
      raise Unsupported, "unsupported HTTP method" unless writing || route["method"] == "GET"
      path, action = route.fetch("target").split("#", 2)
      raise Unsupported, "unknown controller target" unless path && action
      file, method, helpers = @classes.controller(path, action, writing:)
      line = method.location.start_line
      endpoint = if writing
        RecordWrite.new(@classes, @input, route, file, helpers).compile(statements(method.body))
      else
        compile(statements(method.body))
      end
      if %w[list one json].include?(endpoint[:kind])
        endpoint[:content_type] = "application/json; charset=utf-8"
      end
      endpoints << endpoint.merge(route:)
    rescue Unsupported => error
      issues << { file:, line:, reason: error.message }
    end
    { endpoints:, issues: }
  end

  private

  def compile(nodes)
    return response(nodes.first) if nodes.one?
    assignment, result = nodes
    unless nodes.size == 2 &&
        (assignment.is_a?(Prism::LocalVariableWriteNode) || assignment.is_a?(Prism::InstanceVariableWriteNode))
      raise Unsupported, "untranslated action statements"
    end
    return response(result, assignment) unless result.is_a?(Prism::IfNode)
    alternative = result.respond_to?(:subsequent) ? result.subsequent : result.consequent
    unless local?(result.predicate, assignment) && alternative.is_a?(Prism::ElseNode)
      raise Unsupported, "expected record presence check"
    end
    found = response(single(statements(result.statements)), assignment)
    absent = response(single(statements(alternative.statements)))
    unless found[:kind] == "one" && absent[:status] == 404 &&
        (absent[:kind] == "empty" || (absent[:kind] == "json" && !absent[:body].nil?))
      raise Unsupported, "expected one record or a static 404"
    end
    found.merge(missing_status: 404, missing: absent[:body])
  end

  def response(call, assignment = nil)
    options = single(arguments(call))
    raise Unsupported, "expected a controller response" if call.receiver
    if call.name == :head && !assignment
      code = status(options)
      endpoint = { kind: "empty", status: code }
      unless [204, 205, 304].include?(code)
        format = @route.dig("defaults", "format", "value") || "html"
        endpoint[:content_type] = { "html" => "text/html", "json" => "application/json" }.fetch(format) {
          raise Unsupported, "unknown head response format"
        }
      end
      return endpoint
    end
    raise Unsupported, "expected render" unless call.name == :render
    opts = pairs(options, options: true)
    code = status(opts.delete("status"))
    raise Unsupported, "response body for bodyless status" if [204, 205, 304].include?(code)
    if !assignment && opts.keys == ["plain"] && opts["plain"].is_a?(Prism::StringNode)
      return { kind: "text", status: code, body: opts["plain"].unescaped }
    end
    value = opts.delete("json")
    raise Unsupported, "unsupported rendering options" unless value && (opts.keys - %w[only except]).empty?
    if assignment
      raise Unsupported, "untranslated assignment" unless local?(value, assignment)
      value = assignment.value
    end
    if value.is_a?(Prism::CallNode)
      query = Relation.new(@classes, @input, @route).compile(value, opts)
      if query[:kind] == "one"
        raise Unsupported, "unknown missing record response" unless code == 200
        query[:missing_status] = 200
      end
      return query.merge(status: code)
    end
    raise Unsupported, "projection on literal JSON" unless opts.empty?
    if value.is_a?(Prism::StringNode)
      # Rails sends an already serialized JSON string as is.
      return { kind: "text", status: code, body: value.unescaped, content_type: "application/json; charset=utf-8" }
    end
    { kind: "json", status: code, body: literal(value) }
  end
end

puts JSON.generate(Actions.new(*JSON.parse(STDIN.read)).read)
