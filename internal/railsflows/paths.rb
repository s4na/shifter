# A route can supply an original path value only when every binding of
# this action has that segment. Never fall back to a query or body field.
class PathSites
  include Syntax

  READERS = %i[[] fetch dig permit expect require required].freeze

  def initialize(routes, method, definitions)
    @keys = []
    return if definitions.key?("params") || definitions.key?("params=")
    common = routes.map { |route| segments(route) }.reduce(&:intersection)
    return if common.empty? || opaque?(method.body)
    @keys = common
  end

  def match(node)
    return if @keys.empty? || !%i[[] fetch dig].include?(node.name) || node.block
    return unless params?(node.receiver) && node.call_operator_loc&.slice != "&."
    args = node.arguments&.arguments.to_a
    return unless args.one? && (args.first.is_a?(Prism::SymbolNode) || args.first.is_a?(Prism::StringNode))
    key = args.first.unescaped
    key if @keys.include?(key)
  end

  private

  def segments(route)
    defaults = route.fetch("defaults", {})
    route.fetch("path").split("/").filter_map do |part|
      key = part[/\A:([a-zA-Z_]\w*)\z/, 1]
      key unless defaults.key?(key) || %w[action controller format].include?(key)
    end
  end

  def params?(node)
    local_call?(node) && node.name == :params && !node.arguments && !node.block
  end

  # Do not offer a binding after an assignment, mutator, or escape of the
  # params object. Changes made elsewhere still need a controller review.
  def opaque?(node, parent = nil, receiver = false)
    return true if local_call?(node) && node.name == :params=
    if receiver && node.is_a?(Prism::CallNode) && params?(node.receiver) && %i[[] fetch dig].include?(node.name)
      return true
    end
    if params?(node)
      return !(parent.is_a?(Prism::CallNode) && parent.receiver == node && READERS.include?(parent.name))
    end
    node.compact_child_nodes.any? do |child|
      chained = node.is_a?(Prism::CallNode) ? node.receiver == child : receiver
      opaque?(child, node, chained)
    end
  end
end
