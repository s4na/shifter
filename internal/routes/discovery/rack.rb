# Match one constant Rack reply. Give the route mapper a fresh inert callable.
# The actual reply is data for the application reader, never a route target.
module RackReplies
  private

  def rack_endpoint(node)
    params = node.parameters
    args = params.parameters if params.is_a?(Prism::BlockParametersNode)
    body = node.body
    unless args&.requireds&.one? && args.requireds.first.is_a?(Prism::RequiredParameterNode) &&
        args.compact_child_nodes.one? && params.locals.empty? &&
        body.is_a?(Prism::StatementsNode) && body.body.one? && body.body.first.is_a?(Prism::ArrayNode)
      raise RouteSyntaxError, "expected a constant Rack lambda with one argument"
    end
    status, headers, chunks = values = body.body.first.elements
    unless values.size == 3 && status.is_a?(Prism::IntegerNode) &&
        (200..599).cover?(status.value) && ![204, 205, 304].include?(status.value) &&
        headers.is_a?(Prism::HashNode) && headers.elements.one? &&
        chunks.is_a?(Prism::ArrayNode) && chunks.elements.all? { |item| item.is_a?(Prism::StringNode) }
      raise RouteSyntaxError, "unsupported Rack status, headers or body"
    end
    fields = literal(headers)
    media = fields["content-type"]
    text = literal(chunks).join
    unless ["application/json", "text/plain; charset=utf-8", "text/html; charset=utf-8"].include?(media) &&
        text.encoding == Encoding::UTF_8 && text.valid_encoding?
      raise RouteSyntaxError, "unsupported Rack content type or encoding"
    end
    endpoint = ->(_env) { raise "not a runtime endpoint" }
    @rack[endpoint] = { status: status.value, content_type: media, body: text }
    endpoint
  end
end
