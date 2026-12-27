# A member constraint can be opaque even when a collection has no ID.
# Recognize one fixed GET before any competing collection declarations.
# Return AST locations and literal data only. Never resolve the ID or run
# a source regexp, block or application method.
class CollectionRedirect
  attr_reader :resource, :path, :extensions, :segment, :line, :destination, :omitted

  CANONICAL = %w[index show create new update destroy].freeze
  ACTIONS = (CANONICAL + ["edit"]).freeze
  SEGMENT = /\A[A-Za-z0-9_-]+\z/
  CONSTANT = /\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/
  FORMATS = %r{\A/([a-zA-Z0-9_]{1,64}(?:\|[a-zA-Z0-9_]{1,64}){1,15})/\z}

  # A custom member name or shallow nesting can let a sibling occupy
  # the same path. Only ordinary fixed prefixes and format rules compose.
  def self.simple_scope?(name, args, options)
    return false unless name == :scope && args.empty? && (options.keys - %i[path constraints defaults]).empty?
    return false unless %i[constraints defaults].all? { |k| (options.fetch(k, {}).keys - [:format]).empty? }
    !options.key?(:path) || (options[:path].is_a?(String) && SEGMENT.match?(options[:path]))
  end

  def read(call)
    return unless call.name == :resources && (children = body(call))
    name, options = arguments(call)
    return unless name && options && (options.keys - %w[only path constraints]).empty?
    return unless name.is_a?(Prism::SymbolNode) && literal_segment?(name)
    return unless actions?(options["only"])
    path = options.fetch("path", name)
    return unless literal_segment?(path)
    constraints = pairs(options["constraints"])
    return unless constraints && constraints.keys.sort == %w[format id]
    id = constraints.fetch("id")
    return unless id.is_a?(Prism::ConstantReadNode) || id.is_a?(Prism::ConstantPathNode)
    return unless CONSTANT.match?(id.slice)
    formats = constraints.fetch("format")
    return unless formats.is_a?(Prism::RegularExpressionNode) && (match = FORMATS.match(formats.slice))
    @extensions = match[1].split("|")
    return unless @extensions.uniq == @extensions
    @resource, @path = name.unescaped.to_sym, path.unescaped

    groups, others = children.partition { |node| direct?(node, :collection) }
    return unless groups.one? && others.all? { |node| separate?(node) }
    group = groups.first
    return unless !group.arguments && (items = body(group))
    leaf = items.first
    return unless direct?(leaf, :get) && !leaf.block
    part, opts = arguments(leaf)
    return unless part.is_a?(Prism::StringNode) && literal_segment?(part) && opts&.keys == ["to"]
    @segment, @line = part.unescaped, leaf.location.start_line
    @destination = opts.fetch("to")
    return unless direct?(@destination, :redirect) && !@destination.block
    # A later explicit HEAD binding could override GET for HEAD requests.
    return unless items.drop(1).all? { |sibling| ordinary?(sibling) }
    @omitted = children.flat_map { |child| child == group ? items.drop(1) : [child] }
    self
  end

  private

  def direct?(node, name)
    node.is_a?(Prism::CallNode) && !node.receiver && node.name == name
  end

  def body(call)
    block = call.block
    block.body.body if block.is_a?(Prism::BlockNode) && !block.parameters && block.body.is_a?(Prism::StatementsNode)
  end

  def literal_segment?(node, pattern = SEGMENT)
    return false unless node.is_a?(Prism::SymbolNode) || node.is_a?(Prism::StringNode)
    node.unescaped.ascii_only? && pattern.match?(node.unescaped)
  end

  def arguments(call)
    args = call.arguments&.arguments.to_a
    return [args.first, {}] if args.one?
    [args.first, pairs(args.last)] if args.size == 2 && args.last.is_a?(Prism::KeywordHashNode)
  end

  def pairs(node)
    return unless node.is_a?(Prism::HashNode) || node.is_a?(Prism::KeywordHashNode)
    node.elements.each_with_object({}) do |pair, result|
      return unless pair.is_a?(Prism::AssocNode) && pair.key.is_a?(Prism::SymbolNode)
      key = pair.key.unescaped
      return if result.key?(key)
      result[key] = pair.value
    end
  end

  def actions?(node)
    return true unless node
    actions = node.is_a?(Prism::ArrayNode) ? node.elements : [node]
    actions.all? { |item| literal_segment?(item) && ACTIONS.include?(item.unescaped) }
  end

  # Earlier member actions and nested resources with their own fixed
  # segment need at least two segments after the resource path. A shallow
  # route, an unknown block or a collection sibling could take priority.
  def separate?(call)
    return false unless call.is_a?(Prism::CallNode) && !call.receiver
    name, opts = arguments(call)
    return false unless literal_segment?(name) && opts
    if call.name == :get
      # Canonical actions can map directly to /:id without a suffix.
      return !call.block && opts.keys == ["on"] && opts["on"].slice == ":member" &&
        !CANONICAL.include?(name.unescaped)
    end
    return false unless %i[resources resource].include?(call.name)
    return false unless (opts.keys - %w[only except param controller constraints defaults]).empty?
    return false unless opts.values.all? { |value| static?(value) }
    return true unless call.block
    body(call)&.all? do |child|
      next false unless direct?(child, :get) && !child.block
      path, local = arguments(child)
      local && (local.keys - %w[to as on constraints]).empty? && local.values.all? { |v| static?(v) } &&
        path.is_a?(Prism::StringNode) && literal_segment?(path, %r{\A/?[A-Za-z0-9_-]+\z})
    end
  end

  def ordinary?(node, nested = false)
    return false unless node.is_a?(Prism::CallNode) && !node.receiver
    path, opts = arguments(node)
    return false unless literal_segment?(path) && opts && (opts.keys - %w[to as]).empty?
    return false unless opts.values.all? { |value| static?(value) }
    if node.name == :namespace && !nested
      return body(node)&.all? { |entry| ordinary?(entry, true) }
    end
    %i[get post put patch delete].include?(node.name) && !node.block
  end

  def static?(node)
    case node
    when Prism::StringNode, Prism::SymbolNode, Prism::RegularExpressionNode then true
    when Prism::ArrayNode then node.elements.all? { |item| static?(item) }
    when Prism::HashNode then pairs(node)&.values&.all? { |value| static?(value) }
    else false
    end
  end
end
