# frozen_string_literal: true

require "prism"
require "active_support/inflector"

# Each syntax reader runs in a fresh Ruby process. Apply only literal English
# rules to its inflector, without loading or evaluating any initializer.
module StaticInflections
  module_function

  def read(source)
    reject if source.match?(/[\x00\x04\x1a]/)
    parsed = Prism.parse(source)
    reject unless parsed.success? && parsed.source.source.encoding == Encoding::UTF_8 && !parsed.data_loc
    parsed.value.statements.body.each do |node|
      reject(node) unless node.is_a?(Prism::CallNode) && !node.safe_navigation? &&
                          node.receiver&.slice == "ActiveSupport::Inflector" && node.name == :inflections
      args = node.arguments&.arguments.to_a
      reject(node) unless args.empty? || (args.one? && args.first.is_a?(Prism::SymbolNode) && args.first.unescaped == "en")
      block = node.block
      reject(node) unless block.is_a?(Prism::BlockNode)
      params = block.parameters
      reject(node) unless params.is_a?(Prism::BlockParametersNode) && params.locals.empty?
      fields = params.parameters&.compact_child_nodes.to_a
      reject(node) unless fields.one? && fields.first.is_a?(Prism::RequiredParameterNode)
      next unless block.body
      reject(node) unless block.body.is_a?(Prism::StatementsNode)
      block.body.body.each { |call| rule(call, fields.first.name) }
    end
  end

  def rule(call, receiver)
    reject(call) unless call.is_a?(Prism::CallNode) && !call.safe_navigation? && !call.block &&
                        call.receiver.is_a?(Prism::LocalVariableReadNode) && call.receiver.name == receiver
    words = call.arguments&.arguments.to_a.map do |arg|
      reject(arg) unless arg.is_a?(Prism::StringNode) && arg.unescaped.ascii_only?
      arg.unescaped
    end
    rules = ActiveSupport::Inflector.inflections(:en)
    case call.name
    when :irregular
      reject(call) unless words.size == 2 && words.all? { |word| word.match?(/\A[a-z]{1,64}\z/) }
      rules.irregular(*words)
    when :acronym
      reject(call) unless words.one? && words.first.match?(/\A[A-Z][A-Za-z0-9]{0,63}\z/)
      rules.acronym(words.first)
    else reject(call)
    end
  end

  def reject(node = nil)
    abort("unsupported inflections" + (node ? " at line #{node.location.start_line}" : ""))
  end
end
