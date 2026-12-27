# frozen_string_literal: true

# A helper call is an explicit request for a caller-provided value. Its
# operands must be plain lookups. Neither the scanner nor the generated
# code loads methods from the application.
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
    when Prism::IntegerNode
      { op: "literal", literal: node.value }
    when Prism::OrNode
      { op: "or", path: lookup(node.left), item: value(node.right) }
    when Prism::AndNode
      { op: "and", path: lookup(node.left), item: value(node.right) }
    when Prism::IfNode
      alternative = node.respond_to?(:subsequent) ? node.subsequent : node.consequent
      require_shape(!node.if_keyword_loc && alternative.is_a?(Prism::ElseNode))
      { op: "choice", path: lookup(node.predicate),
        item: value(single(node.statements)), fallback: value(single(alternative.statements)) }
    when Prism::CallNode
      return helper(node) if node.arguments
      if node.call_operator_loc&.slice == "&."
        require_shape(!node.block && !node.opening_loc)
        return { op: "safe", path: lookup(node.receiver), name: key(node.name) }
      end
      { op: "lookup", path: lookup(node) }
    else
      { op: "lookup", path: lookup(node) }
    end
  end

  def single(statements)
    require_shape(statements.is_a?(Prism::StatementsNode) && statements.body.one?)
    statements.body.first
  end

  def helper(node)
    name = node.name.to_s
    require_shape(!node.block && node.opening_loc && name.match?(/\A[a-z_]\w*\??\z/))
    require_shape(!node.receiver || node.call_operator_loc&.slice == ".")
    args = node.arguments.arguments.dup
    keywords = args.last.is_a?(Prism::KeywordHashNode) ? options(args.pop) : {}
    { op: "helper", name: name, path: node.receiver ? lookup(node.receiver) : [],
      args: args.map { |arg| lookup(arg) }, keywords: keywords.transform_values { |arg| lookup(arg) } }
  end

  def cache_key(node)
    if node.is_a?(Prism::ArrayNode)
      node.elements.each { |key| lookup(key) }
    else
      lookup(node)
    end
  end
end
