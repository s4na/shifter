# Evaluate the subject once. A when list short-circuits from left to right.
# Keep each condition in the method frame so assignments and returns work.
module Expressions
  def case_expression(node, target)
    subject = value(node.predicate) if node.predicate
    node.conditions.each do |arm|
      matched = fresh
      line "#{matched} := false"
      arm.conditions.each do |condition|
        line "if !#{matched} {"
        if subject
          check_pattern(condition)
          line "#{matched} = c.caseMatch(#{value(condition)}, #{subject})"
        else
          line "#{matched} = truth(#{value(condition)})"
        end
        line "}"
      end
      line "if #{matched} {"
      sequence(arm.statements, target)
      line "} else {"
    end
    sequence(alternative(node)&.statements, target)
    node.conditions.size.times { line "}" }
  end

  def check_pattern(node)
    case node
    when Prism::NilNode, Prism::TrueNode, Prism::FalseNode, Prism::IntegerNode,
         Prism::StringNode, Prism::SymbolNode, Prism::RegularExpressionNode
      return
    when Prism::ConstantReadNode
      name = @context.constant(@owner, node)
      return if %w[String Integer Symbol Float Hash Array TrueClass FalseClass NilClass].include?(name)
    end
    reject(node, "unsupported case pattern")
  end
end
