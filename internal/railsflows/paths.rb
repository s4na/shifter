# A route can supply an original path value only when every binding of
# this action has that segment. Never fall back to a query or body field.
class PathSites
  include Syntax

  PATH_READERS = %i[[] fetch dig].freeze
  READERS = (PATH_READERS + %i[permit expect require required]).freeze

  def initialize(routes, method, definitions)
    @keys = []
    @copies = {}
    return if definitions.key?("params") || definitions.key?("params=")
    common = routes.map { |route| segments(route) }.reduce(&:intersection)
    return if !method.body || common.empty? || opaque?(method.body)
    @keys = common
  end

  def match(node)
    return if @keys.empty? || !PATH_READERS.include?(node.name) || node.block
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

  # Ruby strings can be mutated through another reference. Keep a possible
  # alias even after reassignment, as it may survive on another branch.
  def shared_value?(node)
    case node
    when Prism::LocalVariableReadNode, Prism::InstanceVariableReadNode
      @copies[node.name]
    when Prism::CallNode
      # require, expect and permit can also return a shared string,
      # although their own checks cannot be replaced by a path lookup.
      params?(node.receiver) && READERS.include?(node.name)
    else
      node.compact_child_nodes.any? { |child| shared_value?(child) }
    end
  end

  # Do not offer a binding after an assignment, mutator, or escape of the
  # params object. Changes made elsewhere still need a controller review.
  def opaque?(node, parent = nil, receiver = false)
    return true if local_call?(node) && node.name == :params=
    case node
    when Prism::LocalVariableWriteNode, Prism::InstanceVariableWriteNode,
        Prism::LocalVariableAndWriteNode, Prism::InstanceVariableAndWriteNode,
        Prism::LocalVariableOrWriteNode, Prism::InstanceVariableOrWriteNode
      @copies[node.name] = true if shared_value?(node.value)
    when Prism::MultiWriteNode
      return true if shared_value?(node.value)
    when Prism::CallNode, Prism::LocalVariableReadNode, Prism::InstanceVariableReadNode
      return true if receiver && shared_value?(node)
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
