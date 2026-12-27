# Follow one direct call at the very end of an action. A helper's locals
# have a separate scope and do not inherit input bindings from its caller.
class ActionTail
  include Syntax

  attr_reader :call, :target, :argument

  def initialize(method, methods, definitions)
    return unless method.body.is_a?(Prism::StatementsNode)
    last = method.body.body.last
    if last.is_a?(Prism::ReturnNode)
      args = last.arguments&.arguments.to_a
      last = args.first if args.one?
    end
    return unless local_call?(last) && !last.block && last.call_operator_loc&.slice != "&."
    name = last.name.to_s
    helper = methods[name]
    return unless helper && helper != method && definitions.fetch(name, []).one?
    return unless helper.body.is_a?(Prism::StatementsNode)
    return unless accepts?(helper, arguments(last))
    @call, @target = last, helper
  end

  private

  def accepts?(helper, args)
    return args.empty? unless helper.parameters
    params = helper.parameters.compact_child_nodes
    return false unless params.one? && params.first.is_a?(Prism::RequiredParameterNode)
    return false unless args.one? && (args.first.is_a?(Prism::TrueNode) || args.first.is_a?(Prism::FalseNode))
    # Only expose a constant if it is still the original value. Keep all
    # argument-dependent work within the final render's body hook.
    prefix = helper.body.body[0...-1]
    return false if prefix.any? { |node| references?(node, params.first.name) }
    @argument = args.first.is_a?(Prism::TrueNode)
    true
  end

  def references?(node, name)
    case node
    when Prism::LocalVariableReadNode, Prism::LocalVariableTargetNode, Prism::LocalVariableWriteNode,
        Prism::LocalVariableOperatorWriteNode, Prism::LocalVariableAndWriteNode, Prism::LocalVariableOrWriteNode
      return true if node.name == name
    end
    node.compact_child_nodes.any? { |child| references?(child, name) }
  end
end
