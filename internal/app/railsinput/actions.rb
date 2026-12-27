class Actions
  include Syntax

  def initialize(input, files, health)
    @input = input
    @classes = Declarations.new(files)
    @health = Health.new(health, files) if health
  end

  def read
    endpoints, issues = [], []
    Array(@input.dig("routes", "routes")).each_with_index do |route, index|
      file, line = route.values_at("file", "line")
      if @health&.match?(index)
        endpoints << @health.endpoint(index, route)
        next
      end
      @route = route
      writing = %w[POST PUT PATCH DELETE].include?(route["method"])
      raise Unsupported, "unsupported HTTP method" unless writing || route["method"] == "GET"
      path, action = route.fetch("target").split("#", 2)
      raise Unsupported, "unknown controller target" unless path && action
      file, method, helpers, @framework, loader = @classes.controller(path, action, writing:)
      line = method.location.start_line
      endpoint = if writing
        raise Unsupported, "unexpected loader before create" if route["method"] == "POST" && loader.any?
        RecordWrite.new(@classes, @input, route, file, helpers).compile(loader + statements(method.body))
      else
        read_action(loader, statements(method.body))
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

  def read_action(loader, nodes)
    return compile(nodes) if loader.empty?
    raise Unsupported, "loader without action" if nodes.empty?
    return compile(loader + nodes) if loader.one?
    first, guard = loader
    found = response(single(nodes), first, guarded: true)
    absent = response(single(statements(guard.statements)))
    unless absent[:kind] == "json" && absent[:body].is_a?(Hash)
      raise Unsupported, "expected a fixed JSON error"
    end
    with_missing(found, absent)
  end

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
    found = response(single(statements(result.statements)), assignment, guarded: true)
    absent = response(single(statements(alternative.statements)))
    with_missing(found, absent)
  end

  def with_missing(found, absent)
    unless (found[:kind] == "one" || found[:parent_table]) && absent[:status] == 404 &&
        (absent[:kind] == "empty" || (absent[:kind] == "json" && !absent[:body].nil?))
      raise Unsupported, "expected one record or a static 404"
    end
    if found[:parent_table] && !absent[:body].is_a?(Hash)
      raise Unsupported, "expected a JSON object for a missing parent"
    end
    found.merge(missing_status: 404, missing: absent[:body])
  end

  def response(call, assignment = nil, guarded: false)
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
    if assignment && opts.key?("formats")
      projection = ViewProjection.new(@input, @route, @framework)
      relation = Relation.new(@classes, @input, @route)
      return projection.compile(assignment, opts, relation, guarded:).merge(status: code)
    end
    value = opts.delete("json")
    raise Unsupported, "unsupported rendering options" unless value && (opts.keys - %w[only except]).empty?
    if assignment && guarded && !local?(value, assignment)
      return RelatedRead.new(@classes, @input, @route).compile(assignment, value, opts).merge(status: code)
    end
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
