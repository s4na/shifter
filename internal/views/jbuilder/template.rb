# frozen_string_literal: true

class Template
  include Values
  attr_reader :line

  def compile(source)
    @line = 1
    tree = Prism.parse(source)
    require_shape(tree.success? && tree.data_loc.nil?, "invalid or incomplete view")
    build(tree.value.statements)
  end

  def build(body)
    require_shape(body.is_a?(Prism::StatementsNode) && !body.body.empty?, "expected builder statements")
    fields = {}
    parts = []
    body.body.each do |statement|
      @line = statement.location.start_line
      if statement.is_a?(Prism::IfNode) || statement.is_a?(Prism::UnlessNode)
        parts << condition(statement)
        next
      end
      require_shape(statement.is_a?(Prism::CallNode) && statement.call_operator_loc&.slice == "." &&
                    path(statement.receiver) == ["json"], "expected a direct builder call")
      name = statement.name.to_s
      args = statement.arguments&.arguments.to_a
      block = statement.block
      case name
      when "call", "extract!"
        require_shape(!block && args.size >= 2)
        base = lookup(args.first)
        args.drop(1).each do |attr|
          field = symbol(attr)
          add(fields, field, { op: "lookup", path: base + [field] })
        end
      when "partial!", "array!", "cache!"
        node = root(name, args, block)
        return node if body.body.one?
        require_shape(!%w[array collection].include?(node[:op]), "mixed root declarations")
        parts << node
      else
        require_shape(!%w[initialize method_missing send object_id instance_eval instance_exec __id__ __send__].include?(name))
        add(fields, key(name), field_value(args, block))
      end
    end
    return { op: "object", fields: fields } if parts.empty?
    parts << { op: "object", fields: fields } unless fields.empty?
    { op: "merge", parts: parts }
  end

  def condition(statement)
    if statement.is_a?(Prism::IfNode)
      other = statement.respond_to?(:subsequent) ? statement.subsequent : statement.consequent
      op = "if"
    else
      other = statement.respond_to?(:else_clause) ? statement.else_clause : statement.consequent
      op = "unless"
    end
    require_shape(!other || other.is_a?(Prism::ElseNode), "expected a simple branch")
    guard = predicate(statement.predicate)
    node = { op: op, item: build(statement.statements) }
    paths = checks(guard)
    paths ? node[:checks] = paths : node[:source] = guard
    node[:fallback] = build(other.statements) if other
    node
  end

  # Keep the compact report for conjunctions of simple data paths.
  def checks(node)
    return [node[:path]] if node[:op] == "lookup"
    return unless node[:op] == "and"
    left = checks(node[:source])
    right = checks(node[:item])
    left + right if left && right
  end

  def add(fields, name, node)
    require_shape(!fields.key?(name), "duplicate output key")
    fields[name] = node
  end

  def root(name, args, block)
    case name
    when "cache!"
      # JSON shape only, with caching disabled. Reject computed cache keys.
      require_shape(args.one? && parameters(block).empty?)
      cache_key(args.first)
      build(block.body).merge(uncached: true)
    when "array!"
      block ? array(args, block) : inline(args, "collection")
    when "partial!"
      require_shape(!block)
      if args.one?
        opts = options(args.first)
        require_shape(opts.keys.sort == %w[as collection partial])
        return partial("collection", opts["partial"], symbol(opts["as"]), opts["collection"])
      end
      require_shape(args.size == 2)
      opts = options(args.last)
      require_shape(opts.size == 1)
      local, source = opts.first
      require_shape(!%w[as cached collection locals partial layout handlers formats].include?(local))
      partial("partial", args.first, local, source)
    end
  end

  def partial(op, view, local, source)
    require_shape(!%w[json local_assigns].include?(local))
    node = { op: op, view: partial_name(view), local: local }
    if op == "collection" && source.is_a?(Prism::CallNode) && source.name == :+
      node.merge(source: list(source))
    elsif source.is_a?(Prism::CallNode) && source.arguments
      node.merge(source: helper(source))
    else
      node.merge(path: lookup(source))
    end
  end

  def inline(args, op)
    require_shape(args.size == 2)
    opts = options(args.last)
    cache = opts.delete("cached") if op == "collection"
    require_shape(opts.keys.sort == %w[as partial])
    node = partial(op, opts["partial"], symbol(opts["as"]), args.first)
    node[:uncached] = true if cache && collection_cache?(cache)
    node
  end

  def array(args, block)
    params = parameters(block)
    require_shape(args.one? && params.size == 1 && !%w[json local_assigns].include?(params.first))
    { op: "array", path: lookup(args.first), local: params.first, item: build(block.body) }
  end

  def field_value(args, block)
    if block
      return array(args, block) unless args.empty?
      require_shape([[], ["json"]].include?(parameters(block)))
      return build(block.body)
    end
    return value(args.first) if args.one?
    inline(args, "inline")
  end
end

files = JSON.parse(STDIN.read)
views = {}
issues = []
files.each do |file, source|
  name = file.delete_prefix("app/views/")
  reader = Template.new
  begin
    raise Unsupported, "expected a JSON view" unless name.end_with?(".json.jbuilder")
    views[name] = reader.compile(source)
  rescue Unsupported => error
    issues << { file: file, line: reader.line || 1, reason: error.message }
  end
end
puts JSON.generate(views: views, issues: issues)
