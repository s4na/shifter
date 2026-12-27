class RouteSyntaxError < StandardError; end

# Recognize a routing endpoint, never a controller redirect or a user callback.
# Keep the mapper object as the key so ordinary controller targets cannot claim
# the behavior, including when a namespace changes the controller prefix.
module RouteRedirects
  private

  def route_options(hash, verb)
    options = {}
    hash.elements.each do |pair|
      raise RouteSyntaxError, "dynamic route options" unless pair.is_a?(Prism::AssocNode)
      key = literal(pair.key)
      raise RouteSyntaxError, "duplicate route option" if options.key?(key)
      node = pair.value
      target = verb == :get && (key == :to || key.is_a?(String))
      options[key] = if target && node.is_a?(Prism::LambdaNode)
        rack_endpoint(node)
      elsif target &&
          node.is_a?(Prism::CallNode) && !node.receiver && node.name == :redirect
        redirect_endpoint(node)
      elsif key == :constraints && verb == :scope && node.is_a?(Prism::HashNode)
        scope_constraints(node)
      else
        literal(node)
      end
    end
    options
  end

  FIXED_PATH = %r{\A(?:/[a-zA-Z0-9_~-]+)+\z}

  def redirect_endpoint(call)
    args = call.arguments&.arguments.to_a.dup
    options = args.last.is_a?(Prism::KeywordHashNode) ? literal(args.pop) : {}
    status = options.fetch(:status, 301)
    unless (options.keys - [:status]).empty? && [301, 302, 303, 307, 308].include?(status)
      raise RouteSyntaxError, "unsupported redirect status or options"
    end
    path = if args.one? && !call.block && args.first.is_a?(Prism::StringNode)
      value = literal(args.first)
      raise RouteSyntaxError, "expected a fixed local redirect path" unless FIXED_PATH.match?(value)
      value
    elsif args.empty? && call.block.is_a?(Prism::BlockNode)
      redirect_path(call.block)
    else
      raise RouteSyntaxError, "unsupported redirect"
    end
    endpoint = @mapper.redirect(path, status:)
    @redirects[endpoint] = "redirect:#{status}:#{path}"
    endpoint
  end

  def redirect_path(block)
    formals = block.parameters
    body = block.body
    if formals.is_a?(Prism::BlockParametersNode) && formals.locals.empty? &&
        formals.parameters&.requireds&.size == 2 && formals.parameters.compact_child_nodes.size == 2 &&
        formals.parameters.requireds.all? { |p| p.is_a?(Prism::RequiredParameterNode) } &&
        body.is_a?(Prism::StatementsNode) && body.body.one?
      params, request = formals.parameters.requireds.map(&:name)
      text = body.body.first
      if params != request && text.is_a?(Prism::InterpolatedStringNode) && text.parts.size == 3
        mount, prefix, value = text.parts
        key = redirect_key(value, params)
        call = interpolated_call(mount, request)
        if call && call.name == :script_name && !call.arguments && key &&
            prefix.is_a?(Prism::StringNode) && prefix.unescaped.ascii_only? && prefix.unescaped.end_with?("/") &&
            FIXED_PATH.match?(prefix.unescaped.delete_suffix("/"))
          return "#{prefix.unescaped}:#{key}"
        end
      end
    end
    raise RouteSyntaxError, "expected a mounted path and one route parameter"
  end

  def interpolated_call(node, receiver)
    return unless node.is_a?(Prism::EmbeddedStatementsNode) && node.statements&.body&.one?
    call = node.statements.body.first
    return unless call.is_a?(Prism::CallNode) && !call.block && !call.safe_navigation? &&
      call.receiver.is_a?(Prism::LocalVariableReadNode) && call.receiver.name == receiver
    call
  end

  def redirect_key(node, params)
    call = interpolated_call(node, params)
    return unless call&.name == :[] && call.arguments&.arguments&.one?
    key = call.arguments.arguments.first
    key.unescaped if key.is_a?(Prism::SymbolNode) && key.unescaped.ascii_only? && key.unescaped.match?(/\A[a-zA-Z_]\w*\z/)
  end
end
