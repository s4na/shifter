# An occurrence is a reusable response, never evidence that an action
# reaches it. The caller must preserve branch conditions and side effects.
class RailsReplies
  include Syntax

  def read(files)
    @responses, @issues = [], []
    files.each do |file, source|
      @file = file
      parsed = Prism.parse(source)
      abort "#{file}:#{parsed.errors.first.location.start_line}: syntax error" unless parsed.success?
      declarations(parsed.value.statements, "")
    end
    { responses: @responses, issues: @issues }
  end

  private

  def declarations(body, prefix)
    return unless body.is_a?(Prism::StatementsNode)
    body.body.each do |node|
      next unless node.is_a?(Prism::ClassNode) || node.is_a?(Prism::ModuleNode)
      name = node.constant_path.slice
      next unless name.match?(/\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/)
      qualified = name.start_with?("::") ? name.delete_prefix("::") : prefix + name
      if node.is_a?(Prism::ModuleNode)
        declarations(node.body, qualified + "::")
      elsif node.superclass && qualified.end_with?("Controller") && node.body.is_a?(Prism::StatementsNode)
        @controller = qualified
        controller(node.body.body)
      end
    end
  end

  def controller(nodes)
    visible, actions, hidden = true, [], []
    nodes.each do |node|
      if node.is_a?(Prism::CallNode) && !node.receiver && %i[private protected public].include?(node.name)
        args = arguments(node)
        args.each { |arg| reject_override(arg) if arg.is_a?(Prism::DefNode) }
        if args.empty?
          visible = node.name == :public
        elsif node.name != :public
          args.each { |arg| hidden << name(arg) unless arg.is_a?(Prism::DefNode) }
        end
      elsif node.is_a?(Prism::DefNode) && !node.receiver
        reject_override(node)
        actions << node if visible && !node.parameters && node.body
      end
    end
    actions.each do |action|
      next if hidden.include?(action.name.to_s)
      @action = action.name.to_s
      scan(action.body)
    end
  rescue Unsupported => error
    issue(nodes.first, error.message)
  end

  def reject_override(node)
    raise Unsupported, "controller overrides a response method" if %i[render head redirect_to].include?(node.name)
  end

  def scan(node, responder = nil)
    case node
    when Prism::DefNode, Prism::ClassNode, Prism::ModuleNode, Prism::SingletonClassNode, Prism::LambdaNode
      return
    when Prism::CallNode
      if %i[head render redirect_to redirect_back redirect_back_or_to].include?(node.name) &&
          (!node.receiver || node.receiver.is_a?(Prism::SelfNode))
        record(node)
        return
      end
      # A block can change self. Only follow the respond_to DSL and its
      # branches through the parameter of that specific block.
      if node.block
        return unless node.block.is_a?(Prism::BlockNode) && node.block.body
        if !node.receiver && node.name == :respond_to
          params = node.block.parameters
          return unless params.is_a?(Prism::BlockParametersNode)
          arg = params.parameters&.requireds&.first
          scan(node.block.body, arg.name) if arg.is_a?(Prism::RequiredParameterNode)
        elsif responder && node.receiver.is_a?(Prism::LocalVariableReadNode) && node.receiver.name == responder
          scan(node.block.body)
        end
        return
      end
    end
    node.compact_child_nodes.each { |child| scan(child, responder) }
  end

  def issue(node, reason)
    @issues << { file: @file, line: node.location.start_line, column: node.location.start_column + 1,
                 controller: @controller, reason: }
  end

  def record(node)
    args = arguments(node)
    reply = case node.name
    when :head then { kind: "head", status: status(single(args)) }
    when :render then render_reply(single(args))
    when :redirect_to then redirect_reply(args)
    else raise Unsupported, "dynamic redirect"
    end
    line, column = node.location.start_line, node.location.start_column + 1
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
    unless (1..2).cover?(args.size) && args.first.is_a?(Prism::StringNode)
      raise Unsupported, "expected a fixed redirect path"
    end
    opts = args.size == 2 ? pairs(args.last, options: true) : {}
    code = opts.key?("status") ? status(opts.delete("status")) : 302
    raise Unsupported, "unsupported redirect options" unless opts.empty?
    { kind: "redirect", status: code, value: utf8(args.first) }
  end

  def utf8(node)
    value = node.unescaped.dup.force_encoding(Encoding::UTF_8)
    raise Unsupported, "expected UTF-8 text" unless value.valid_encoding?
    value
  end
end

puts JSON.generate(RailsReplies.new.read(JSON.parse(STDIN.read)))
