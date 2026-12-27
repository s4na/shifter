# Compile statements in source order. Only a terminal reply can replace a
# manual operation. A nonterminal render in Rails does not exit the method.
class ActionSteps
  include Syntax
  include DynamicBodies

  def initialize(file, replies, filters, paths, views)
    @views = views
    @format = nil
    @negotiated = false
    @file, @replies, @filters, @paths = file, replies, filters, paths
    @hooks, @useful = [], false
  end

  # A helper may contain unsupported Ruby. In that case leave the whole
  # call as one manual operation without retaining any tentative hooks.
  def plan(method, manual_reply:, tail: nil)
    compile(method, manual_reply, tail)
  rescue Unsupported
    raise unless tail
    self.class.new(@file, @replies, @filters, @paths, @views).plan(method, manual_reply:)
  end

  private

  def compile(method, manual_reply, tail)
    @review_media = manual_reply
    source = hook("around", method)
    clauses = RescueClauses.new(method.body)
    steps = tail_steps(method, tail) if tail
    steps ||= normal_steps(method, clauses.body)
    if clauses.any? && @hooks.none? { |h| %w[run predicate finish].include?(h[:kind]) }
      raise Unsupported, "rescue requires an explicit operation"
    end
    # A media type selected before an exception can change even a literal
    # rescue response. In that case leave every rescue reply to the caller.
    @review_media ||= @negotiated
    rescues = clauses.compile do |clause, classes, variable|
      { source: at(clause), classes:, variable:, steps: sequence(clause.statements, true, 0) }.compact
    end
    raise Unsupported, "no reusable branch, filter or terminal response" unless @useful || rescues.any?
    { source:, hooks: @hooks, steps:, rescues:, bindings: [] }
  end

  def tail_steps(method, tail)
    items = statements(method.body)
    render = tail.header ? items.last : statements(tail.target.body).last
    body = dynamic_body(render)
    return unless body
    if tail.header
      body[:header] = { source: at(tail.header), name: tail.name }
      before = before_tail(items, 2)
    else
      body[:call] = { source: at(tail.call), target: at(tail.target), argument: tail.argument }.compact
      before = before_tail(items)
      # A helper can see params after an earlier change. A path or filter
      # inferred for the original action is not proof of its value here.
      @in_helper = true
      before.concat(before_tail(statements(tail.target.body)))
    end
    inputs = inspect_expression(render, true)
    before << { op: "finish", key: hook("finish", render, nil, inputs, body:) }
    @useful = true
    before
  end

  def before_tail(items, count = 1)
    prefix = items[0...-count]
    raise Unsupported, "statements after return" if prefix.last.is_a?(Prism::ReturnNode)
    ordered(prefix, false, 0)
  end

  def normal_steps(method, statements_node)
    body = statements(statements_node)
    if (candidate = @views.implicit) && (body.empty? || body.last.is_a?(Prism::InstanceVariableWriteNode))
      steps = sequence(statements_node, false, 0)
      steps << view_step(method, candidate)
    else
      sequence(statements_node, true, 0)
    end
  end

  def view_step(node, candidate)
    @useful = true
    key = hook("finish", node, "view", view: candidate)
    { op: "finish", key: }
  end

  def at(node)
    "#{@file}:#{node.location.start_line}:#{node.location.start_column + 1}"
  end

  def hook(kind, node, suffix = nil, inputs = [], view: nil, body: nil, wildcard: nil)
    key = [at(node), suffix].compact.join(":")
    ending = "#{@file}:#{node.location.end_line}:#{node.location.end_column + 1}"
    @hooks << { key:, end: ending, kind:, inputs:, view:, body:, wildcard: }.compact
    key
  end

  def sequence(body, terminal, depth)
    ordered(statements(body), terminal, depth)
  end

  def ordered(items, terminal, depth)
    raise Unsupported, "too many nested branches" if depth > 24
    items.each_with_index.map do |node, i|
      last = i == items.length - 1
      raise Unsupported, "statements after return" if !last && node.is_a?(Prism::ReturnNode)
      step(node, terminal && last, depth)
    end
  end

  def step(node, terminal, depth)
    case node
    when Prism::ReturnNode
      expr = node.arguments && single(node.arguments.arguments)
      return reply(expr) if fixed?(expr)
      return manual("finish", node, expr)
    when Prism::IfNode, Prism::UnlessNode
      return branch(node, terminal, depth)
    when Prism::CallNode
      return reply(node) if terminal && fixed?(node)
      return formats(node, depth) if terminal && local_call?(node) && node.name == :respond_to && node.block
    end
    manual(terminal ? "finish" : "run", node, node)
  end

  def fixed?(node)
    return false if @review_media
    node.is_a?(Prism::CallNode) && @replies.key?(at(node)) &&
      %i[head render redirect_to].include?(node.name)
  end

  def reply(node)
    @useful = true
    r = @replies.fetch(at(node))
    segment = nil
    option = case r.fetch("kind")
    when "head" then "head_format" unless [204, 205, 304].include?(r.fetch("status"))
    when "redirect" then "origin"
    when "route_redirect"
      arg = single(arguments(arguments(node).first))
      segment = hook("segment", arg, nil, inspect_expression(arg))
      "origin"
    end
    # Rails uses the negotiated format for head inside respond_to. An
    # unqualified head outside it defaults to HTML for an Accept wildcard.
    wildcard = (@format || :html) if option == "head_format"
    key = option && hook(option, node, wildcard:)
    flash = hook("flash", node, "flash") if r["flash"]
    { op: "reply", reply: at(node), key:, segment:, flash: }.compact
  end

  def branch(node, terminal, depth)
    @useful = true
    key = hook("predicate", node.predicate, nil, inspect_expression(node.predicate))
    yes = side(node, node.statements, terminal, depth, "then")
    # Prism renamed the alternative accessor after Ruby 3.3.
    alt = if node.respond_to?(:subsequent)
      node.subsequent
    elsif node.respond_to?(:else_clause)
      node.else_clause
    else
      node.consequent
    end
    no = if alt.is_a?(Prism::IfNode)
      raise Unsupported, "too many nested branches" if depth >= 24
      [branch(alt, terminal, depth + 1)]
    else
      side(node, alt&.statements, terminal, depth, "else")
    end
    { op: node.is_a?(Prism::UnlessNode) ? "unless" : "if", key:, then: yes, else: no }
  end

  def side(node, body, terminal, depth, suffix)
    steps = sequence(body, terminal, depth + 1)
    return steps if steps.any? || !terminal
    [{ op: "finish", key: hook("finish", node, suffix) }]
  end

  def formats(node, depth)
    @negotiated = true
    b = node.block
    unless !node.arguments && b.is_a?(Prism::BlockNode) && b.parameters.is_a?(Prism::BlockParametersNode)
      raise Unsupported, "expected a simple respond_to block"
    end
    param = single(b.parameters.parameters&.compact_child_nodes.to_a)
    raise Unsupported, "expected a format parameter" unless param.is_a?(Prism::RequiredParameterNode)
    # A JSON object cannot preserve the declaration order through a Go
    # map. Record which branch Rails would choose for a bare */*.
    index = @hooks.size
    key = hook("format", node)
    choices = {}
    statements(b.body).each do |call|
      unless call.is_a?(Prism::CallNode) && call.receiver.is_a?(Prism::LocalVariableReadNode) &&
          call.receiver.name == param.name && !call.arguments && call.call_operator_loc&.slice == "." &&
          (!call.block || (call.block.is_a?(Prism::BlockNode) && !call.block.parameters)) &&
          !%i[any all].include?(call.name) && !choices.key?(call.name)
        raise Unsupported, "unsupported format selection"
      end
      outer, @format = @format, call.name
      choices[call.name] = if !@review_media && @format == :json && !call.block && (candidate = @views.implicit)
        [view_step(call, candidate)]
      else
        side(call, call.block&.body, true, depth, "implicit")
      end
      @format = outer
    end
    raise Unsupported, "empty respond_to block" if choices.empty?
    @hooks.fetch(index)[:wildcard] = choices.keys.first
    @useful = true if choices.size > 1
    { op: "format", key:, formats: choices }
  end

  def manual(kind, node, expr)
    if !@review_media && kind == "finish" && (!@format || @format == :json) && (candidate = @views.explicit(expr))
      return view_step(node, candidate)
    end
    inputs = expr ? inspect_expression(expr, kind == "finish") : []
    body = dynamic_body(expr) if !@review_media && kind == "finish"
    @useful = true if body
    { op: kind, key: hook(kind, node, nil, inputs, body:) }
  end

  def inspect_expression(expr, terminal = false)
    inputs = []
    walk(expr) do |node, receiver|
      next unless node.is_a?(Prism::CallNode)
      if local_call?(node) &&
          %i[head render redirect_to redirect_back redirect_back_or_to].include?(node.name) &&
          !(terminal && node == expr)
        raise Unsupported, "nonterminal or nested response"
      end
      if !receiver && !@in_helper && (filter = @filters.match(node))
        inputs << { source: at(node), kind: "filter", filter: }
        @useful = true
        next :skip_children
      elsif !receiver && !@in_helper && (path = @paths.match(node))
        inputs << { source: at(node), kind: "path", path: }
        @useful = true
        next :skip_children
      elsif local_call?(node) && node.name == :params
        inputs << { source: at(node), kind: "params" }
      elsif node.receiver && %i[where find find_by find_by! includes first take last order pluck].include?(node.name)
        inputs << { source: at(node), kind: "possible_read" }
      end
    end
    inputs
  end

  def walk(node, receiver = false, &block)
    case node
    when Prism::BlockNode, Prism::LambdaNode, Prism::DefNode, Prism::ClassNode, Prism::ModuleNode,
        Prism::RescueNode, Prism::RescueModifierNode, Prism::EnsureNode, Prism::BreakNode, Prism::NextNode, Prism::ReturnNode,
        Prism::IfNode, Prism::UnlessNode, Prism::CaseNode, Prism::CaseMatchNode, Prism::WhileNode, Prism::UntilNode,
        Prism::ForNode, Prism::YieldNode, Prism::RedoNode, Prism::RetryNode
      raise Unsupported, "control flow inside a manual operation"
    end
    return if yield(node, receiver) == :skip_children
    node.compact_child_nodes.each do |child|
      # Parentheses and other wrappers can hide a chained call. Inputs
      # passed as arguments belong to that operation, not to its receiver.
      chained = node.is_a?(Prism::CallNode) ? node.receiver == child : receiver
      walk(child, chained, &block)
    end
  end
end
