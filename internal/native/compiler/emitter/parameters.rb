# Ruby decides whether a trailing keyword hash is a positional value from
# the callee's signature. An explicit {...} is always positional.
class MethodParameters
  include Syntax
  attr_reader :required, :optional, :keywords, :required_keys, :optional_keys

  def initialize(params)
    @required, @optional, @keywords = params&.requireds.to_a, params&.optionals.to_a, params&.keywords.to_a
    if params && (required + optional + keywords != params.compact_child_nodes ||
        !required.all? { |arg| arg.is_a?(Prism::RequiredParameterNode) })
      reject(params, "unsupported method parameters")
    end
    @required_keys = keywords.grep(Prism::RequiredKeywordParameterNode).map { |param| param.name.to_s }
    @optional_keys = keywords.grep(Prism::OptionalKeywordParameterNode).map { |param| param.name.to_s }
    reject(params, "unsupported keyword parameters") unless required_keys.size + optional_keys.size == keywords.size
    # A repeated underscore name does not overwrite the first local in Ruby.
    keywords.each do |param|
      next unless param.name.to_s.start_with?("_")
      reject(param, "repeated keyword parameter") unless param.respond_to?(:repeated_parameter?) && !param.repeated_parameter?
    end
  end

  def check(node, arity)
    trailing = node.arguments&.arguments&.last if node.is_a?(Prism::CallNode)
    keys = []
    if !keywords.empty? && trailing.is_a?(Prism::KeywordHashNode)
      arity -= 1
      keys = trailing.elements.map do |pair|
        unless pair.is_a?(Prism::AssocNode) && pair.key.is_a?(Prism::SymbolNode)
          reject(pair, "expected literal keyword")
        end
        pair.key.unescaped
      end
    end
    unless (required.size..required.size + optional.size).cover?(arity)
      reject(node, "wrong method arity")
    end
    reject(node, "missing keyword") unless (required_keys - keys).empty?
    reject(node, "unknown keyword") unless (keys - required_keys - optional_keys).empty?
  end
end
