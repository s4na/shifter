# Ruby local slots belong to a method or a block. A block captures outer
# slots by lexical depth and has fresh parameters on every invocation.
class Function
  include Syntax
  include Expressions

  def initialize(context, owner, static = false)
    @context, @owner, @static = context, owner, static
    @serial, @scopes = 0, []
  end

  def method_body(identifier, node)
    required, optional = arguments(node.parameters)
    capture("func #{identifier}(c *frame, args []any) any", node.locals) do
      @returnable = true
      minimum, maximum = required.length, required.length + optional.length
      line "if len(args) < #{minimum} || len(args) > #{maximum} { raise(\"ArgumentError\") }"
      required.each_with_index { |param, i| line "#{slot(param)} = arg(args, #{i})" }
      optional.each_with_index do |param, i|
        index = minimum + i
        line "if len(args) > #{index} {"
        line "#{slot(param)} = arg(args, #{index})"
        line "} else {"
        emit(param.value, "#{slot(param)} = ")
        line "}"
      end
      if node.body.is_a?(Prism::BeginNode)
        protected_body(node.body)
      else
        sequence(node.body, "return ")
      end
    end
  end

  def callback(node)
    reject(node, "expected a parameterless block") if node.parameters
    capture("func(c *frame) any", node.locals) { sequence(node.body, "return ") }
  end

  def initializer(node)
    capture("func(c *frame) any", []) { emit(node, "return ") }
  end

  private

  def fresh
    @serial += 1
    "t#{@serial}"
  end

  def line(code)
    @lines << code
  end

  def capture(signature, locals)
    saved, @lines = @lines, ["#{signature} {"]
    @scopes << locals.to_h { |name| [name, fresh] }
    @scopes.last.each_value do |v|
      line "var #{v} any"
      line "_ = #{v}"
    end
    yield
    @scopes.pop
    code = (@lines << "}").join("\n")
    @lines = saved
    code
  end

  def slot(node, depth = 0)
    @scopes.fetch(-1 - depth).fetch(node.name) { reject(node, "unresolved local variable") }
  end

  def local(node)
    slot(node, node.depth)
  end

  def arguments(params)
    return [[], []] unless params
    required, optional = params.requireds, params.optionals
    unless (required + optional) == params.compact_child_nodes &&
        required.all? { |arg| arg.is_a?(Prism::RequiredParameterNode) }
      reject(params, "expected positional parameters")
    end
    [required, optional]
  end

  def block_function(node)
    return "nil" unless node
    if node.is_a?(Prism::BlockArgumentNode) && node.expression.is_a?(Prism::SymbolNode)
      method = name(node.expression)
      reject(node, "dynamic block method") if DYNAMIC.include?(method.to_sym)
      @context.check_selector(node, method, 0)
      return "func(args ...any) any { if len(args) == 0 {raise(\"ArgumentError\")}; return c.send(arg(args,0),#{quote(method)},args[1:],nil) }"
    end
    params = node.parameters if node.is_a?(Prism::BlockNode)
    unless node.is_a?(Prism::BlockNode) && (!params || params.is_a?(Prism::BlockParametersNode))
      reject(node, "unsupported block parameters")
    end
    required, optional = arguments(params&.parameters)
    reject(node, "optional block parameters") unless optional.empty?
    capture("func(args ...any) any", node.locals) do
      line "args = unpack(args)" if required.size > 1
      required.each_with_index { |param, i| line "#{slot(param)} = arg(args, #{i})" }
      sequence(node.body, "return ")
    end
  end

  def protected_body(node)
    clause = node.rescue_clause
    if node.begin_keyword_loc || !clause || node.else_clause || node.ensure_clause ||
        clause.reference || clause.exceptions.empty? || alternative(clause)
      reject(node, "expected one method-level rescue")
    end
    classes = clause.exceptions.map { |exc| @context.constant(@owner, exc, exception: true) }
    line "return c.protect(func() any {"
    sequence(node.statements, "return ")
    line "}, #{names(classes)}, func() any {"
    sequence(clause.statements, "return ")
    line "})"
  end
end
