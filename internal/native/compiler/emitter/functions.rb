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
    params = MethodParameters.new(node.parameters)
    capture("func #{identifier}(c *frame, args []any) any", node.locals) do
      @returnable = true
      bind_parameters(params)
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

  def slot(node, depth = 0, name: node.name)
    @scopes.fetch(-1 - depth).fetch(name) { reject(node, "unresolved local variable") }
  end

  def local(node)
    slot(node, node.depth)
  end

  def bind_parameters(params)
    if params.keywords.empty?
      line "args = positional(args)"
    else
      line "args, keywords := splitKeywords(args, #{names(params.required_keys)}, #{names(params.optional_keys)})"
    end
    minimum = params.required.size
    line "checkArity(args, #{minimum}, #{minimum + params.optional.size})"
    params.required.each_with_index { |param, i| line "#{slot(param)} = arg(args, #{i})" }
    params.optional.each_with_index do |param, i|
      index = minimum + i
      line "if len(args) > #{index} {"
      line "#{slot(param)} = arg(args, #{index})"
      line "} else {"
      emit(param.value, "#{slot(param)} = ")
      line "}"
    end
    params.keywords.each do |param|
      lookup = "keywords[sym(#{quote(param.name)})]"
      if param.is_a?(Prism::RequiredKeywordParameterNode)
        line "#{slot(param)} = #{lookup}"
      else
        line "if val, ok := #{lookup}; ok {"
        line "#{slot(param)} = val"
        line "} else {"
        emit(param.value, "#{slot(param)} = ")
        line "}"
      end
    end
  end

  def block_function(node)
    return "nil" unless node
    if node.is_a?(Prism::BlockArgumentNode) && node.expression.is_a?(Prism::SymbolNode)
      method = name(node.expression)
      reject(node, "dynamic block method") if DYNAMIC.include?(method.to_sym)
      @context.check_selector(node, method, 0)
      return "func(args ...any) any { if len(args) == 0 {raise(\"ArgumentError\")}; return c.send(arg(args,0),#{quote(method)},args[1:],nil) }"
    end
    reject(node, "unsupported block") unless node.is_a?(Prism::BlockNode)
    parameters = block_parameters(node.parameters)
    capture("func(args ...any) any", node.locals) do
      line "args = c.unpack(args)" if parameters.size > 1
      parameters.each_with_index { |name, i| line "#{slot(node, name: name)} = arg(args, #{i})" }
      sequence(node.body, "return ")
    end
  end

  def block_parameters(params)
    case params&.type
    when nil then []
    when :numbered_parameters_node
      (1..params.maximum).map { |i| :"_#{i}" }
    when :it_parameters_node
      # Prism can parse it even when the host Ruby treats it as a call.
      reject(params, "implicit it requires Ruby 3.4") if RUBY_VERSION.start_with?("3.3.")
      [] # ItLocalVariableReadNode reads args[0] without a local slot.
    when :block_parameters_node
      parameters = MethodParameters.new(params.parameters)
      reject(params, "unsupported block parameters") unless parameters.optional.empty? && parameters.keywords.empty?
      parameters.required.map(&:name)
    else reject(params, "unsupported block parameters")
    end
  end

  def protected_body(node)
    clause = node.rescue_clause
    if node.begin_keyword_loc || !clause || node.else_clause || node.ensure_clause
      reject(node, "expected method-level rescue without else or ensure")
    end
    line "return c.protect(func() any {"
    sequence(node.statements, "return ")
    line "},"
    while clause
      reject(clause, "unsupported rescue variable") if clause.reference
      classes = clause.exceptions.map { |exc| @context.constant(@owner, exc, exception: true) }
      classes = ["StandardError"] if classes.empty?
      line "rescueClause{#{names(classes)}, func() any {"
      sequence(clause.statements, "return ")
      line "}},"
      clause = alternative(clause)
    end
    line ")"
  end
end
