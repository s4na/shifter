# Each operand with observable effects is evaluated in Ruby order into a
# temporary. In particular a later argument may reassign an earlier local.
module Expressions
  DYNAMIC = %i[send __send__ public_send eval class_eval module_eval instance_eval instance_exec
               define_method method_missing require require_relative load system exec fork spawn exit].freeze

  def value(node)
    temp = fresh
    line "var #{temp} any"
    emit(node, "#{temp} = ")
    temp
  end

  def sequence(body, target)
    items = statements(body)
    return line("#{target}any(nil)") if items.empty?
    items.each_with_index do |node, index|
      last = index == items.size - 1
      if node.is_a?(Prism::ReturnNode)
        reject(node, "nonlocal or nonterminal return") unless last && @returnable && @scopes.one?
        arg = node.arguments && one(node.arguments.arguments, node)
        emit(arg, "return ")
      else
        emit(node, last ? target : "_ = ")
      end
    end
  end

  def emit(node, target)
    case node
    when Prism::CaseNode
      case_expression(node, target)
    when Prism::IfNode, Prism::UnlessNode
      test = value(node.predicate)
      line "if #{'!' if node.is_a?(Prism::UnlessNode)}truth(#{test}) {"
      sequence(node.statements, target)
      line "} else {"
      other = alternative(node)
      if other.is_a?(Prism::IfNode)
        emit(other, target)
      else
        sequence(other&.statements, target)
      end
      line "}"
    when Prism::AndNode, Prism::OrNode
      left = value(node.left)
      line "if #{'!' if node.is_a?(Prism::OrNode)}truth(#{left}) {"
      emit(node.right, target)
      line "} else {"
      line "#{target}#{left}"
      line "}"
    when Prism::LocalVariableWriteNode
      slot = local(node)
      emit(node.value, "#{slot} = ")
      line "#{target}#{slot}"
    when Prism::LocalVariableOrWriteNode, Prism::LocalVariableAndWriteNode
      conditional_write(node, target, local(node))
    when Prism::InstanceVariableOrWriteNode, Prism::InstanceVariableAndWriteNode
      name = instance_name(node)
      slot = fresh
      line "#{slot} := c.get(#{name})"
      conditional_write(node, target, slot) { line "c.set(#{name}, #{slot})" }
    when Prism::IndexOrWriteNode, Prism::IndexAndWriteNode
      index_write(node, target)
    when Prism::MultiWriteNode
      multiple(node, target)
    when Prism::CallNode
      call(node, target)
    when Prism::ParenthesesNode
      sequence(node.body, target)
    when Prism::ImplicitNode
      emit(node.value, target)
    else
      line "#{target}#{expression(node)}"
    end
  end

  def instance_name(node)
    reject(node, "class instance variable") if @static
    quote(node.name)
  end

  def conditional_write(node, target, slot)
    line "if #{'!' if node.operator == '||='}truth(#{slot}) {"
    emit(node.value, "#{slot} = ")
    yield if block_given?
    line "}"
    line "#{target}#{slot}"
  end

  # Keep the original receiver and key across the read and the conditional
  # write. The result is the old value or the RHS, never the setter's result.
  def index_write(node, target)
    args = node.arguments&.arguments.to_a
    unless args.one? && !node.block && !node.safe_navigation? &&
        !args.first.is_a?(Prism::SplatNode) && !args.first.is_a?(Prism::KeywordHashNode)
      reject(node, "unsupported index assignment")
    end
    receiver = value(node.receiver) unless node.receiver.is_a?(Prism::SelfNode)
    key = value(args.first)
    slot = fresh
    line "#{slot} := #{invocation(node, receiver, :[], [key])}"
    conditional_write(node, target, slot) do
      line invocation(node, receiver, :[]=, [key, slot])
    end
  end

  def multiple(node, target)
    original = value(node.value)
    unpack_targets(node, original)
    line "#{target}#{original}"
  end

  def unpack_targets(node, original)
    reject(node, "unsupported trailing targets") unless node.rights.empty?
    values = fresh
    line "#{values} := c.unpack([]any{#{original}})"
    line "_ = #{values}"
    node.lefts.each_with_index do |left, i|
      assign_target(left, "arg(#{values}, #{i})")
    end
    rest = node.rest
    return unless rest
    return if rest.type == :implicit_rest_node
    reject(rest, "unsupported assignment rest") unless rest.is_a?(Prism::SplatNode)
    if rest.expression
      assign_target(rest.expression, "array(#{values}[min(len(#{values}), #{node.lefts.length}):]...)")
    end
  end

  def assign_target(node, item)
    case node
    when Prism::LocalVariableTargetNode
      line "#{local(node)} = #{item}"
    when Prism::InstanceVariableTargetNode
      line "c.set(#{instance_name(node)}, #{item})"
    when Prism::MultiTargetNode
      unpack_targets(node, item)
    else reject(node, "unsupported assignment target")
    end
  end

  def call(node, target)
    required_param = node.name == :require && node.receiver.is_a?(Prism::CallNode) &&
      node.receiver.name == :params && !node.receiver.receiver && !node.receiver.arguments && !node.receiver.block
    reject(node, "dynamic method invocation") if DYNAMIC.include?(node.name) && !required_param
    # Ruby permits a private call on literal self, even with &., but not
    # on another expression that evaluates to the very same object.
    receiver = value(node.receiver) if node.receiver && !node.receiver.is_a?(Prism::SelfNode)
    guarded = node.safe_navigation? && receiver
    if guarded
      line "if #{receiver} == nil {"
      line "#{target}any(nil)"
      line "} else {"
    end
    operands = node.arguments&.arguments.to_a
    args = operands.map { |n| value(n) }
    args[-1] = "keywordHash{#{args.last}}" if operands.last.is_a?(Prism::KeywordHashNode)
    text = invocation(node, receiver, node.name, args, block_function(node.block))
    # Setters return the right hand side, even if the method returns something else.
    if node.attribute_write?
      reject(node, "unsupported setter") if args.empty? || node.block
      line text
      line "#{target}#{args.last}"
    else
      line "#{target}#{text}"
    end
    line "}" if guarded
  end

  def invocation(node, receiver, name, args, block = "nil")
    @context.check_call(@owner, @static, node, name.to_s, args.size)
    prefix = if receiver
      "c.send(#{receiver}, "
    elsif node.receiver
      "c.invokeSelf("
    else
      "c.invoke("
    end
    params = args.empty? ? "nil" : "[]any{#{args.join(",")}}"
    "#{prefix}#{quote(name)}, #{params}, #{block})"
  end

  def expression(node)
    return "arg(args, 0)" if node&.type == :it_local_variable_read_node
    case node
    when nil, Prism::NilNode then "any(nil)"
    when Prism::TrueNode then "true"
    when Prism::FalseNode then "false"
    when Prism::SelfNode then "c.self"
    when Prism::IntegerNode
      reject(node, "integer outside signed 64 bits") unless (-(2**63)...2**63).cover?(node.value)
      "int64(#{node.value})"
    when Prism::StringNode then quote(node.unescaped)
    when Prism::SymbolNode then "sym(#{quote(node.unescaped)})"
    when Prism::InterpolatedStringNode then interpolate(node)
    when Prism::RegularExpressionNode
      reject(node, "unsupported regular expression modifiers") unless node.closing.match?(%r{\A/[im]*\z})
      flags = node.closing.delete_prefix("/").tr("m", "s")
      # Ruby always treats ^ and $ as line anchors. Its /m toggles dot-all.
      prefix = "(?m#{flags})"
      "regex(#{quote(prefix + node.unescaped)})"
    when Prism::ArrayNode then "array(#{node.elements.map { |entry| value(entry) }.join(",")})"
    when Prism::HashNode, Prism::KeywordHashNode then dictionary(node)
    when Prism::LocalVariableReadNode then local(node)
    when Prism::InstanceVariableReadNode then "c.get(#{instance_name(node)})"
    when Prism::InstanceVariableWriteNode then "c.set(#{instance_name(node)}, #{value(node.value)})"
    when Prism::ConstantReadNode, Prism::ConstantPathNode
      path = @context.constant(@owner, node)
      "c.constant(#{quote("::" + path)})"
    else reject(node, "unsupported expression #{node.type}")
    end
  end

  def interpolate(node)
    parts = node.parts.map do |part|
      case part
      when Prism::StringNode then quote(part.unescaped)
      when Prism::EmbeddedStatementsNode
        item = value(one(statements(part.statements), part))
        temp = fresh
        line "#{temp} := str(#{item})"
        temp
      else reject(part, "unsupported interpolation")
      end
    end
    parts.join(" + ")
  end

  def dictionary(node)
    if node.is_a?(Prism::KeywordHashNode) && node.elements.one? && node.elements.first.is_a?(Prism::AssocSplatNode)
      return value(node.elements.first.value)
    end
    entries = node.elements.flat_map do |pair|
      reject(pair, "unsupported hash expansion") unless pair.is_a?(Prism::AssocNode)
      [value(pair.key), value(pair.value)]
    end
    "hash(#{entries.join(",")})"
  end
end
