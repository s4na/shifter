# Translate a single GET from its already inspected declarations. The caller
# supplies only the statements selected for this route and its loader.
class RecordRead
  include Syntax

  def initialize(classes, input, route, framework)
    @classes, @input, @route, @framework = classes, input, route, framework
  end

  def compile(loader, body)
    nodes = body.is_a?(Prism::BeginNode) ? [body] : statements(body)
    if nodes.one? && nodes.first.is_a?(Prism::BeginNode)
      raise Unsupported, "unexpected loader before rescued read" unless loader.empty?
      return rescued_find(nodes.first)
    end
    return action(nodes) if loader.empty?
    raise Unsupported, "loader without action" if nodes.empty?
    return action(loader + nodes) if loader.one?
    first, guard = loader
    found = response(single(nodes), first, guarded: true)
    absent = response(single(statements(guard.statements)))
    unless absent[:kind] == "json" && absent[:body].is_a?(Hash)
      raise Unsupported, "expected a fixed JSON error"
    end
    with_missing(found, absent)
  end

  private

  # A normal find_by can return nil. Only lower a raising find when this
  # exact exception is handled around the lookup and its render, and nothing else.
  def rescued_find(block)
    clause = block.rescue_clause
    unless clause && !block.else_clause && !block.ensure_clause && !clause.reference
      raise Unsupported, "expected a single record rescue"
    end
    more = clause.respond_to?(:subsequent) ? clause.subsequent : clause.consequent
    exception = single(clause.exceptions)
    unless !more && exception.is_a?(Prism::ConstantPathNode) &&
        exception.slice.delete_prefix("::") == "ActiveRecord::RecordNotFound"
      raise Unsupported, "expected only ActiveRecord::RecordNotFound"
    end
    absent = response(single(statements(clause.statements)))
    unless absent[:kind] == "json" && absent[:body].is_a?(Hash) && absent[:status] == 404
      raise Unsupported, "expected a static JSON object and 404"
    end
    found = find_render(statements(block.statements))
    with_missing(found.merge(status: 200), absent)
  end

  def find_render(nodes)
    call = nodes.last
    args = single(arguments(call))
    raise Unsupported, "expected a direct render" unless call.name == :render && !call.receiver
    options = pairs(args, options: true)
    lookup = options.delete("json")
    unless lookup && status(options.delete("status")) == 200 && (options.keys - %w[only except]).empty?
      raise Unsupported, "expected JSON record response"
    end
    unless nodes.one?
      assignment = single(nodes[0...-1])
      instance = assignment.is_a?(Prism::InstanceVariableWriteNode) &&
        assignment.name.to_s.match?(/\A@[a-z][a-z_0-9]*\z/) &&
        !%i[@params @request @response].include?(assignment.name) &&
        !ViewProjection::RESERVED.include?(assignment.name)
      unless (assignment.is_a?(Prism::LocalVariableWriteNode) || instance) && local?(lookup, assignment)
        raise Unsupported, "expected the same record in the response"
      end
      lookup = assignment.value
    end
    Relation.new(@classes, @input, @route).primary_key(lookup, options)
  end

  def action(nodes)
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
