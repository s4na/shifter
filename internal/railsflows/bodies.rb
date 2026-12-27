# Preserve how the controller sends the result. The user must implement
# the expression, including any serialization specific to that application.
module DynamicBodies
  private

  def dynamic_body(node)
    return unless local_call?(node) && node.name == :render && !node.block
    opts = pairs(single(arguments(node)), options: true)
    code = status(opts.delete("status"))
    return if [204, 205, 304].include?(code) || opts.size != 1
    kind, value = opts.first
    format = { "plain" => :text, "json" => :json }[kind]
    return unless format && (!@format || @format == format) && dynamic_value?(value)
    { kind:, status: code, source: at(value) }
  rescue Unsupported
    nil
  end

  def dynamic_value?(node)
    case node
    when Prism::CallNode, Prism::LocalVariableReadNode, Prism::InstanceVariableReadNode
      true
    when Prism::ImplicitNode then dynamic_value?(node.value)
    when Prism::ArrayNode then node.elements.any? { |item| dynamic_value?(item) }
    when Prism::HashNode then pairs(node).values.any? { |item| dynamic_value?(item) }
    else false
    end
  end
end
