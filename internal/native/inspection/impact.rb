# Link failed declarations to registrations without inferring that a
# conditional call actually runs. Never evaluate application code.
module RouteImpact
  private

  def try_expansion(order)
    # Expanding one concern can install methods before a later dependency
    # fails. Restore the original index before trying individual actions.
    methods, omitted = @methods.dup, @omitted.dup
    expanded, copy = nil, order.dup
    if check("concern") { expanded = expand_concerns(copy) }
      order.replace(copy)
      return expanded
    end
    @methods, @omitted = methods, omitted
    @concern_scopes = {}.compare_by_identity
    nil
  end

  def direct_action(binding, owner, key, base)
    check_base_verbs(binding, owner) if base == self.class::BASE
    # An include may supply an absent action or callbacks. It cannot replace
    # a controller's own definition under the supported concern rules.
    return unless @methods.key?([owner, false, key])
    method = check_method(owner, false, key, @types[owner], 0, true)
    check_base_action(binding, owner, method) if base == self.class::BASE
  end

  def associate(issue, kind, number)
    return unless issue
    entries = issue[kind] ||= []
    entries << number unless entries.last == number
  end

  def trace_action(owner, method, chain, number, uncertain)
    chain.each { |base| associate(@failed_classes[base], :candidate_routes, number) }
    return unless method
    pending, seen = [method], {}
    until pending.empty?
      id = pending.pop
      next if seen[id]
      seen[id] = true
      direct = id == method && !uncertain
      associate(@failed_methods[id], direct ? :routes : :candidate_routes, number)
      self_calls(id).each do |key|
        child = method_key(owner, false, key)
        pending << child if child && !seen[child]
      end
    end
  end

  def self_calls(id)
    @calls ||= {}
    @calls[id] ||= begin
      calls, nodes = {}, [@methods.fetch(id).first]
      until nodes.empty?
        node = nodes.pop
        if node.is_a?(Prism::CallNode) && (!node.receiver || node.receiver.is_a?(Prism::SelfNode))
          calls[node.name.to_s] = true
        elsif %i[index_or_write_node index_and_write_node].include?(node.type) && node.receiver.is_a?(Prism::SelfNode)
          calls["[]"] = calls["[]="] = true
        end
        next if node.is_a?(Prism::BlockNode) || node.is_a?(Prism::LambdaNode)
        nodes.concat(node.compact_child_nodes)
      end
      calls.keys
    end
  end
end
