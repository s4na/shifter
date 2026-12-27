# A separate diagnostic pass cannot emit a server. Continue at independent
# declaration boundaries and leave dependent phases explicitly unchecked.
class Inspector < APICompiler
  def inspect_files(files, actions)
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
    check("record") { identify_abstract_records }
    inspect_framework(valid)
    # A missing parent can invalidate include expansion across the full graph.
    # Check each unaffected declaration without pruning declarations from it.
    order = (valid - @omitted.keys).sort_by { |owner| lineage(owner).size }
    expanded = nil
    check("concern") { expanded = expand_concerns(order) } if valid.length == @types.length
    @unchecked["concerns"] = [true] unless expanded
    @concern_scopes ||= {}.compare_by_identity
    @instance_methods = @methods.keys.reject { |_, static, _| static }.map(&:last)
    @records = valid.any? { |owner| model?(owner) }
    checked = inspect_bodies(order, expanded)
    blocked = inspect_actions(actions, expanded, valid)
    @unchecked["actions"] = @pending unless @pending.empty?
    {
      files: files.size, types: @types.size, methods_checked: checked,
      blocked: blocked, pending: @pending, unchecked: @unchecked.transform_values(&:size),
      problems: @issues.sort_by { |key, _| key }.map(&:last)
    }
  end

  private

  def record(stage, file, line, column, reason)
    key = [file, line, column, stage, reason]
    @issues[key] = {stage: stage, file: file, line: line, column: column, reason: reason}
  end

  def check(stage, fallback = nil)
    yield
    true
  rescue Unsupported => error
    node = error.node || fallback
    record(stage, @locations[node] || 0, node&.location&.start_line || 0,
           node ? node.location.start_column + 1 : 0, error.reason)
    false
  end

  def collect(node, prefix)
    check("declaration", node) { super }
  end

  def collect_member(owner, node, visible)
    result = visible
    check("member", node) { result = super }
    result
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
      ok = check("class", node) do
        reject(node, "record inheritance is unsupported") if model?(@parents[owner])
        members = (expanded || {}).fetch(owner) { statements(node.body) }
        install(owner, members)
      end
      @failed_classes[owner] = true unless ok
    end
    @methods.each do |id, (node, _)|
      owner, static, = id
      next unless order.include?(owner)
      next if !expanded && @types[owner].is_a?(Prism::ModuleNode)
      checked += 1
      ok = check("method", node) { Function.new(self, owner, static).method_body("audit", node) }
      @failed_methods[id] = true unless ok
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
      if !expanded && chain.any? { |base| includes_module?(@types[base]) }
        # No concern can lift this restriction. Do not assume a missing
        # action or helper until included methods have been resolved.
        if chain.last == BASE
          next n unless check("action", @types[owner]) { check_base_verbs(binding, owner) }
        end
        @pending << n
        next
      end
      next n unless check("action", @types[owner]) { action(binding, owner) }
      method = method_key(owner, false, binding.partition("#").last)
      next n if @failed_methods[method]
      @pending << n if chain.any? { |base| @failed_classes[base] }
      nil
    end
  end

  def includes_module?(node)
    node && statements(node.body).any? { |m| m.is_a?(Prism::CallNode) && m.name == :include }
  end
end

files, actions, rules, views = JSON.parse(STDIN.read)
StaticInflections.read(rules) unless rules.empty?
inspector = Inspector.new
inspector.available_views = views
puts JSON.generate(inspector.inspect_files(files, actions))
