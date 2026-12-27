# Match all the effects of a single write. Never infer a write from a routed
# action name, a filter declaration or a model call in isolation.
class RecordWrite
  include Syntax
  include PresenceBranches

  RESERVED = %w[type lock_version created_at created_on updated_at updated_on].freeze
  IDENTIFIER = /\A[a-z_][a-z_0-9]*\z/

  def initialize(classes, input, route, file, helpers)
    @classes, @input, @route, @file, @helpers = classes, input, route, file, helpers
    @controller, @method = route.fetch("target").split("#", 2)
    @verb = route.fetch("method")
  end

  def compile(nodes)
    conditional = nodes.last.is_a?(Prism::IfNode)
    if conditional
      code, record, steps = checked_write(nodes)
    else
      code, record = response(nodes.last)
      steps = nodes[0...-1]
    end
    call, lookup = operation(steps, record)
    args = arguments(call)
    if @verb == "POST"
      raise Unsupported, "expected record creation" unless call.name == (conditional ? :new : :create!)
      schema, required = table(call.receiver)
      write = { action: "create" }
    else
      lookup ||= call.receiver
      parameter = single(arguments(lookup))
      raise Unsupported, "expected find by primary key" unless lookup.name == :find
      schema, required = table(lookup.receiver)
      path_key = path(parameter)
      if @verb == "DELETE"
        unless %i[destroy destroy!].include?(call.name) && args.empty? && !record
          raise Unsupported, "expected destroy and head :no_content"
        end
        write = { action: "destroy", path_key: }
      else
        unless %w[PATCH PUT].include?(@verb) && call.name == (conditional ? :update : :update!)
          raise Unsupported, "expected record update"
        end
        write = { action: "update", path_key: }
      end
    end
    fields = schema.fetch("columns")
    if conditional
      raise Unsupported, "missing presence validation" if required.empty?
      if @verb == "POST" && required.intersect?(Array(schema["defaults"]))
        raise Unsupported, "presence validation uses a column default"
      end
      write[:required_strings] = required
    elsif @verb != "DELETE" && required.any?
      raise Unsupported, "unhandled validation failure"
    end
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
    table = ActiveSupport::Inflector.tableize(model)
    schema = single(Array(@input.dig("records", "tables")).select { |t| t["name"] == table })
    fields = schema.fetch("columns")
    controller = ActiveSupport::Inflector.camelize(@controller) + "Controller"
    columns = fields.map { |f| f.fetch("name") }
    _, scopes, required = @classes.model(model, controller, columns:)
    raise Unsupported, "overridden model operation" if scopes.keys.intersect?(%w[create! find new validates])
    strings = fields.select { |f| f["kind"] == "string" }.map { |f| f.fetch("name") }
    raise Unsupported, "expected presence on a text column" unless (required - strings).empty?
    require "active_record"
    plain = fields.all? do |field|
      key = field.fetch("name")
      %w[string integer boolean float].include?(field["kind"]) && !RESERVED.include?(key) &&
        !ActiveRecord::Base.dangerous_attribute_method?(key)
    end
    unless plain && schema["key"] == "id" && fields.any? { |f| f["name"] == "id" && f["kind"] == "integer" }
      raise Unsupported, "expected plain writable columns and integer primary key"
    end
    [schema, required]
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
        @route.fetch("path").split("/").any? { |part| part.end_with?(":" + key, "*" + key) }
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
