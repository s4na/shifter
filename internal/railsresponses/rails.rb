# An occurrence is a reusable response, never evidence that an action
# reaches it. The caller must preserve branch conditions and side effects.
class RailsReplies
  include Syntax

  def read(files, named_paths)
    @paths = named_paths || {}
    @responses, @issues = [], []
    index = ControllerIndex.new(files)
    index.each_controller do |controller, file, node|
      @file, @controller = file, controller
      defaults = !@paths.empty?
      _, methods, visible, @review, @defined = index.lookup(controller) do |ancestor|
        defaults &&= !custom_flash_types?(ancestor.body)
      end
      @flash = defaults && standard_flash?(index, controller)
      start = @responses.length
      methods.each do |key, action|
        next unless visible[key] && !action.parameters && action.body
        @action = key
        scan(action.body)
      end
      if @review && @responses.length > start
        source, declaration = @review
        issue(declaration, "review controller declarations before using these responses", source)
      end
    rescue Unsupported => error
      issue(node, error.message)
    end
    { responses: @responses, issues: @issues }
  end

  private

  # A class can remove even the default notice and alert keys. Do not
  # store a message when the controller changes the accepted types.
  def standard_flash?(index, controller)
    return false if %w[flash _flash_types _flash_types=].any? { |key| @defined.key?(key) }
    index.base_controller?(controller)
  end

  def custom_flash_types?(node)
    return false unless node
    return true if node.respond_to?(:name) && %i[_flash_types _flash_types=].include?(node.name)
    return true if node.respond_to?(:write_name) && node.write_name == :_flash_types=
    node.compact_child_nodes.any? { |child| custom_flash_types?(child) }
  end

  def scan(node, responder: nil, format: nil)
    case node
    when Prism::DefNode, Prism::ClassNode, Prism::ModuleNode, Prism::SingletonClassNode, Prism::LambdaNode
      return
    when Prism::CallNode
      if local_call?(node) && %i[head render redirect_to redirect_back redirect_back_or_to].include?(node.name)
        record(node, format)
        return
      end
      # A block can change self. Only follow the respond_to DSL and its
      # branches through the parameter of that specific block.
      if node.block
        return unless node.block.is_a?(Prism::BlockNode) && node.block.body
        if local_call?(node) && node.name == :respond_to
          params = node.block.parameters
          return unless params.is_a?(Prism::BlockParametersNode)
          arg = params.parameters&.requireds&.first
          scan(node.block.body, responder: arg.name, format:) if arg.is_a?(Prism::RequiredParameterNode)
        elsif responder && node.receiver.is_a?(Prism::LocalVariableReadNode) && node.receiver.name == responder
          scan(node.block.body, format: node.name)
        end
        return
      end
    end
    node.compact_child_nodes.each { |child| scan(child, responder:, format:) }
  end

  def issue(node, reason, file = @file)
    @issues << { file:, line: node.location.start_line, column: node.location.start_column + 1,
                 controller: @controller, reason: }
  end

  # respond_to can set the media type before render or redirect_to.
  # Keep a fixed reply only where its handler would send the same type.
  def compatible?(reply, format)
    return true unless format
    case reply[:kind]
    when "head" then [204, 205, 304].include?(reply[:status]) || %i[html json text].include?(format)
    when "plain" then format == :text
    when "json" then format == :json
    when "redirect", "route_redirect" then format == :html
    end
  end

  def record(node, format)
    args = arguments(node)
    reply = case node.name
    when :head then { kind: "head", status: status(single(args)) }
    when :render then render_reply(single(args))
    when :redirect_to then redirect_reply(args)
    else raise Unsupported, "dynamic redirect"
    end
    raise Unsupported, "review media type selected by respond_to" unless compatible?(reply, format)
    line, column = node.location.start_line, node.location.start_column + 1
    reply[:review_declarations] = true if @review
    @responses << reply.merge(file: @file, line:, column:, controller: @controller, action: @action,
                              key: "#{@file}:#{line}:#{column}")
  rescue Unsupported, JSON::JSONError, EncodingError => error
    issue(node, error.is_a?(Unsupported) ? error.message : "unsupported response encoding")
  end

  def render_reply(options)
    opts = pairs(options, options: true)
    code = status(opts.delete("status"))
    raise Unsupported, "bodyless response status" if [204, 205, 304].include?(code)
    if opts.keys == ["plain"] && opts["plain"].is_a?(Prism::StringNode)
      return { kind: "plain", status: code, value: utf8(opts["plain"]) }
    end
    raise Unsupported, "expected literal plain text or JSON" unless opts.keys == ["json"]
    json = opts.fetch("json")
    # Rails sends a top-level string as already serialized JSON.
    value = json.is_a?(Prism::StringNode) ? utf8(json) : JSON.generate(literal(json))
    { kind: "json", status: code, value: }
  end

  def redirect_reply(args)
    raise Unsupported, "expected a redirect path" unless (1..2).cover?(args.size)
    opts = args.size == 2 ? pairs(args.last, options: true) : {}
    code = opts.key?("status") ? status(opts.delete("status")) : 302
    target = args.first
    if target.is_a?(Prism::StringNode)
      raise Unsupported, "unsupported redirect options" unless opts.empty?
      return { kind: "redirect", status: code, value: utf8(target) }
    end
    redirect = route_helper(target).merge(status: code)
    return redirect if opts.empty?
    kind, value = opts.first
    unless @flash && opts.one? && %w[notice alert].include?(kind) && value.is_a?(Prism::StringNode)
      raise Unsupported, "unsupported redirect options"
    end
    redirect.merge(flash: { kind:, message: utf8(value) })
  end

  # Use paths derived from declarations only. A dynamic argument needs
  # an explicit hook for its authorized, already converted to_param value.
  def route_helper(target)
    args = arguments(target)
    helper = target.name.to_s
    match = helper.match(/\A([a-z]\w*)_(path|url)\z/)
    path = match && @paths[match[1]]
    if !local_call?(target) || !path || @defined.key?(helper) || !standard_path?
      raise Unsupported, "expected a known named route without overrides"
    end
    if !path.include?(":")
      raise Unsupported, "unexpected route helper arguments" unless args.empty?
      return { kind: "redirect", helper:, value: path }
    end
    arg = single(args)
    unless arg.is_a?(Prism::InstanceVariableReadNode) || arg.is_a?(Prism::LocalVariableReadNode) ||
        (local_call?(arg) && !arg.arguments && !arg.block)
      raise Unsupported, "expected a single route value"
    end
    { kind: "route_redirect", helper:, value: path }
  end

  # The caller supplies the origin. A custom path, query or mount point
  # cannot be reproduced by that hook, so reject unknown URL defaults.
  def standard_path?
    return false if %w[url_for url_options default_url_options=].any? { |key| @defined.key?(key) }
    @defined.fetch("default_url_options", []).all? do |method|
      next false unless method.is_a?(Prism::DefNode) && !method.parameters
      expr = single(statements(method.body))
      if expr.is_a?(Prism::CallNode) && !expr.arguments && !expr.block && %i[compact compact_blank].include?(expr.name)
        expr = expr.receiver
      end
      (pairs(expr, options: true).keys - %w[host port protocol]).empty?
    end
  end

  def utf8(node)
    value = node.unescaped.dup.force_encoding(Encoding::UTF_8)
    raise Unsupported, "expected UTF-8 text" unless value.valid_encoding?
    value
  end
end

puts JSON.generate(RailsReplies.new.read(*JSON.parse(STDIN.read)))
