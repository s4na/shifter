# frozen_string_literal: true

# A helper call is an explicit request for a caller-provided value. Its
# operands contain only data and other reviewed calls. Generated
# code cannot load application methods.
module Values
  include Expression

  def value(node)
    case node
    when Prism::TrueNode then { op: "literal", literal: true }
    when Prism::FalseNode then { op: "literal", literal: false }
    when Prism::NilNode then { op: "literal", literal: nil }
    when Prism::StringNode
      require_shape(node.unescaped.valid_encoding?)
      { op: "literal", literal: node.unescaped }
    when Prism::InterpolatedStringNode
      expr, suffix = node.parts
      require_shape(node.parts.size == 2 && expr.is_a?(Prism::EmbeddedStatementsNode) &&
                    suffix.is_a?(Prism::StringNode) && suffix.unescaped.valid_encoding?)
      { op: "suffix", path: lookup(single(expr.statements)), name: suffix.unescaped }
    when Prism::IntegerNode
      { op: "literal", literal: node.value }
    when Prism::OrNode
      { op: "or", path: lookup(node.left), item: value(node.right) }
    when Prism::AndNode
      { op: "and", path: lookup(node.left), item: value(node.right) }
    when Prism::CaseNode
      case_expression(node, "choice") { |arm| value(single(arm)) }
    when Prism::IfNode
      alternative = node.respond_to?(:subsequent) ? node.subsequent : node.consequent
      require_shape(!node.if_keyword_loc && alternative.is_a?(Prism::ElseNode))
      { op: "choice", path: lookup(node.predicate),
        item: value(single(node.statements)), fallback: value(single(alternative.statements)) }
    when Prism::CallNode
      return predicate(node) if node.name == :!
      return helper(node) if node.arguments
      if node.call_operator_loc&.slice == "&."
        require_shape(!node.block && !node.opening_loc)
        return { op: "safe", path: lookup(node.receiver), name: key(node.name) }
      end
      if !node.block && !node.opening_loc && node.call_operator_loc&.slice == "." &&
          node.receiver.is_a?(Prism::CallNode) && node.receiver.arguments
        return { op: "member", name: key(node.name), source: helper(node.receiver) }
      end
      { op: "lookup", path: lookup(node) }
    else
      { op: "lookup", path: lookup(node) }
    end
  end

  # A constant name is data for an explicit resolver. Ordered, lazy
  # branches preserve the first match and never execute a Ruby constant.
  def case_expression(node, op)
    input = { op: "lookup", path: lookup(node.predicate) }
    other = node.respond_to?(:else_clause) ? node.else_clause : node.consequent
    result = yield(other.statements) if other
    result ||= { op: "literal", literal: nil } if op == "choice"
    require_shape(!node.conditions.empty?)
    node.conditions.reverse_each do |arm|
      require_shape(arm.is_a?(Prism::WhenNode) && arm.conditions.one?)
      constant = arm.conditions.first
      require_shape(constant.is_a?(Prism::ConstantReadNode))
      name = { op: "literal", literal: constant.name.to_s }
      guard = { op: "helper", name: "===", operands: [name, input] }
      result = { op:, source: guard, item: yield(arm.statements), fallback: result }
    end
    result
  end

  # Predicates operate on reviewed inputs. Do not permit arbitrary calls
  # or an overloaded index operation on an application object.
  def predicate(node)
    case node
    when Prism::ParenthesesNode
      return predicate(single(node.body))
    when Prism::AndNode, Prism::OrNode
      op = node.is_a?(Prism::AndNode) ? "and" : "or"
      return { op:, source: predicate(node.left), item: predicate(node.right) }
    when Prism::CallNode
      if node.name == :!
        require_shape(node.receiver && !node.arguments && !node.block && !node.call_operator_loc)
        return { op: "not", source: predicate(node.receiver) }
      end
      if node.name == :[]
        require_shape(!node.block && !node.call_operator_loc && node.receiver&.slice == "local_assigns" &&
                      node.arguments&.arguments&.one?)
        name = symbol(node.arguments.arguments.first)
        require_shape(!%w[json as cached collection locals partial layout handlers formats].include?(name))
        require_shape(!name.end_with?("_counter", "_iteration"))
        return { op: "local", name: }
      end
    end
    { op: "lookup", path: lookup(node) }
  end

  def single(statements)
    require_shape(statements.is_a?(Prism::StatementsNode) && statements.body.one?)
    statements.body.first
  end

  def helper(node)
    name = node.name.to_s
    require_shape(!node.block)
    if %w[> >= < <= == != []].include?(name)
      require_shape(node.receiver && !node.call_operator_loc && node.arguments.arguments.one?)
    else
      require_shape(node.opening_loc && name.match?(/\A[a-z_]\w*\??\z/))
      require_shape(!node.receiver || node.call_operator_loc&.slice == ".")
    end
    args = node.arguments.arguments.dup
    keywords = args.last.is_a?(Prism::KeywordHashNode) ? options(args.pop) : {}
    call = { op: "helper", name: name, path: node.receiver ? lookup(node.receiver) : [] }
    operands = args.map { |arg| operand(arg) }
    named = keywords.transform_values { |arg| operand(arg) }
    if (operands + named.values).all? { |expr| expr[:op] == "lookup" }
      call.merge(args: operands.map { |expr| expr[:path] }, keywords: named.transform_values { |expr| expr[:path] })
    else
      call.merge(operands: operands, named: named)
    end
  end

  def operand(node)
    case node
    when Prism::SymbolNode
      { op: "symbol", name: symbol(node) }
    when Prism::ArrayNode
      { op: "arguments", operands: node.elements.map { |item|
        if item.is_a?(Prism::SplatNode)
          require_shape(item.expression)
          { op: "spread", item: operand(item.expression) }
        else
          operand(item)
        end
      } }
    when Prism::StringNode, Prism::IntegerNode, Prism::TrueNode, Prism::FalseNode, Prism::NilNode
      value(node)
    when Prism::CallNode
      return helper(node) if node.arguments
      { op: "lookup", path: lookup(node) }
    else
      { op: "lookup", path: lookup(node) }
    end
  end

  # Only concatenate caller-supplied lists, with an optional empty
  # fallback. No Ruby operator or collection method runs in the renderer.
  def list(node)
    case node
    when Prism::ParenthesesNode
      return list(single(node.body))
    when Prism::OrNode
      require_shape(node.right.is_a?(Prism::ArrayNode) && node.right.elements.empty?)
      return { op: "list_or_empty", path: lookup(node.left) }
    when Prism::CallNode
      if node.name == :+
        require_shape(node.receiver && !node.call_operator_loc && !node.block && node.arguments&.arguments&.one?)
        return { op: "concat", source: list(node.receiver), item: list(node.arguments.arguments.first) }
      end
    end
    { op: "lookup", path: lookup(node) }
  end

  # Render as in Action View with caching disabled. Accept a simple
  # record-specific key, never a lambda that might have other effects.
  def collection_cache?(node)
    return true if node.is_a?(Prism::TrueNode)
    return false if node.is_a?(Prism::FalseNode)
    require_shape(node.is_a?(Prism::LambdaNode))
    params = node.parameters
    require_shape(params.is_a?(Prism::BlockParametersNode) && params.locals.empty?)
    args = params.parameters
    require_shape(args && args.requireds.one? && args.compact_child_nodes == args.requireds)
    arg = args.requireds.first
    require_shape(arg.is_a?(Prism::RequiredParameterNode))
    result = single(node.body)
    keys = result.is_a?(Prism::ArrayNode) ? result.elements : [result]
    require_shape(!keys.empty? && keys.all? { |key| lookup(key).first == arg.name.to_s })
    true
  end

  def cache_key(node)
    if node.is_a?(Prism::ArrayNode)
      node.elements.each { |key| lookup(key) }
    else
      lookup(node)
    end
  end
end
