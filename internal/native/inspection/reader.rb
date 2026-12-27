# A separate diagnostic pass cannot emit a server. Continue at independent
# declaration boundaries and leave dependent phases explicitly unchecked.
class Inspector < APICompiler
  include RouteImpact
  def inspect_files(files, actions, scope_only)
    initialize_index(true)
    @issues, @unchecked, @locations = {}, {}, {}.compare_by_identity
    @failed_methods, @failed_classes, @pending = {}, {}, []
    files.sort.each.with_index(1) do |(_, source), index|
      parsed = Prism.parse(source)
      unless parsed.success? && parsed.source.source.encoding == Encoding::UTF_8
        (@unchecked["syntax"] ||= []) << index
        lines = parsed.errors.map { |error| error.location.start_line }
        (lines.empty? ? [1] : lines).each { |line| record("syntax", index, line, 1, "invalid Ruby source") }
        next
      end
      nodes = [parsed.value]
      until nodes.empty?
        node = nodes.pop
        @locations[node] = index
        nodes.concat(node.compact_child_nodes)
      end
      statements(parsed.value.statements).each { |node| collect(node, "") }
    end
    @types.each_key { |owner| check("parent", @types[owner]) { resolve_parent(owner) } }
    valid = @types.keys.select { |owner| check("parent", @types[owner]) { lineage(owner) } }
    @unchecked["inheritance"] = @types.keys - valid if valid.length < @types.length
    scope = framework_scope(valid)
    return {framework: scope} if scope_only
    check("record") { identify_abstract_records }
    inspect_framework(valid)
    # A missing parent can invalidate include expansion across the full graph.
    # Check each unaffected declaration without pruning declarations from it.
    order = (valid - @omitted.keys).sort_by { |owner| lineage(owner).size }
    expanded = try_expansion(order) if valid.length == @types.length
    @unchecked["concerns"] = [true] unless expanded
    @concern_scopes ||= {}.compare_by_identity
    @instance_methods = @methods.keys.reject { |_, static, _| static }.map(&:last)
    @records = valid.any? { |owner| model?(owner) }
    checked = inspect_bodies(order, expanded)
    blocked = inspect_actions(actions, expanded, valid)
    @unchecked["actions"] = @pending unless @pending.empty?
    {
      framework: scope, files: files.size, types: @types.size, methods_checked: checked,
      blocked: blocked, pending: @pending, unchecked: @unchecked.transform_values(&:size),
      problems: @issues.sort_by { |key, _| key }.map(&:last)
    }
  end

  private

  def record(stage, file, line, column, reason)
    key = [file, line, column, stage, reason]
    @issues[key] ||= {stage: stage, file: file, line: line, column: column, reason: reason}
  end

  def check(stage, fallback = nil, route: nil, &block)
    !diagnose(stage, fallback, route: route, &block)
  end

  def diagnose(stage, fallback = nil, route: nil)
    yield
    nil
  rescue Unsupported => error
    node = error.node || fallback
    issue = record(stage, @locations[node] || 0, node&.location&.start_line || 0,
                   node ? node.location.start_column + 1 : 0, error.reason)
    associate(issue, :routes, route) if route
    issue
  end

  def collect(node, prefix)
    check("declaration", node) { super }
  end

  def collect_member(owner, node, visible)
    result = visible
    check("member", node) { result = super }
    result
  end

  # Count declarations before the compiler prunes framework-owned classes.
  # A partial parse can still identify known exclusions, never prove absence.
  KINDS = {"ActiveJob::Base" => "job", "ActionMailer::Base" => "mailer",
           "ActionCable::Channel::Base" => "channel", "ActionCable::Connection::Base" => "connection"}.freeze

  def framework_scope(valid)
    skipped = valid.filter_map do |owner|
      base = lineage(owner).last
      next unless FRAMEWORK.include?(base)
      node = @types.fetch(owner)
      {kind: KINDS.fetch(base), file: @locations.fetch(node), line: node.location.start_line,
       column: node.location.start_column + 1, methods: statements(node.body).count { |m| m.is_a?(Prism::DefNode) }}
    end
    # A conditional can hide a declaration from collect_member even when
    # the file parses. Compare the full syntax tree to the class index.
    declared = @locations.each_key.count { |node| node.is_a?(Prism::ClassNode) }
    indexed = @types.each_value.count { |node| node.is_a?(Prism::ClassNode) }
    {complete: @issues.empty? && @unchecked.empty? && declared == indexed, skipped: skipped}
  end

  def inspect_framework(valid)
    valid.each do |owner|
      node = @types[owner]
      base = lineage(owner).last
      next unless FRAMEWORK.include?(base)
      statements(node.body).each { |member| check("framework", member) { framework_member(base, member) } }
      @omitted[owner] = true
    end
  end

  def inspect_bodies(order, expanded)
    # The strict compiler still owns the all-or-nothing result. Tests of one
    # class here cannot establish the other classes' runtime dispatch.
    checked = 0
    order.each do |owner|
      node = @types[owner]
      if !expanded && node.is_a?(Prism::ModuleNode)
        (@unchecked["modules"] ||= []) << owner
        next
      end
      @failed_classes[owner] = diagnose("class", node) do
        reject(node, "record inheritance is unsupported") if model?(@parents[owner])
        members = (expanded || {}).fetch(owner) { statements(node.body) }
        install(owner, members)
      end
    end
    @methods.each do |id, (node, _)|
      owner, static, = id
      next unless order.include?(owner)
      next if !expanded && @types[owner].is_a?(Prism::ModuleNode)
      checked += 1
      @failed_methods[id] = diagnose("method", node) do
        Function.new(self, owner, static).method_body("audit", node)
      end
    end
    checked
  end

  # Report a broken action body separately from a declaration we were
  # unable to check. A static Rack response needs no controller method.
  def inspect_actions(actions, expanded, valid)
    actions.each_with_index.filter_map do |(binding, owner, verb), index|
      next unless binding
      @request_methods = {binding => [verb]}
      n = index + 1
      if @types.key?(owner) && !valid.include?(owner)
        @pending << n
        next
      end
      chain = lineage(owner)
      key = binding.partition("#").last
      method = method_key(owner, false, key)
      uncertain = controller?(owner) && chain.any? do |base|
        includes_module?(@types[base]) && (!expanded || !expanded.key?(base))
      end
      trace_action(owner, method, chain, n, uncertain)
      if uncertain
        next n unless check("action", @types[owner], route: n) { direct_action(binding, owner, key, chain.last) }
        @pending << n
        next
      end
      next n unless check("action", @types[owner], route: n) { action(binding, owner) }
      next n if @failed_methods[method]
      @pending << n if chain.any? { |base| @failed_classes[base] }
      nil
    end
  end

  def includes_module?(node)
    node && statements(node.body).any? { |m| m.is_a?(Prism::CallNode) && m.name == :include }
  end
end

files, actions, rules, views, scope_only = JSON.parse(STDIN.read)
StaticInflections.read(rules) unless rules.empty?
inspector = Inspector.new
inspector.available_views = views
puts JSON.generate(inspector.inspect_files(files, actions, scope_only))
