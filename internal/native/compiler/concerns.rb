# Resolve a concern once per controller ancestry. Calls use the controller as
# self, but the method and included block keep their lexical constant scope.
module ControllerConcerns
  private

  def expand_concerns(order)
    @concerns, @concern_scopes = {}, {}.compare_by_identity
    order.each do |owner|
      node = @types[owner]
      next unless node.is_a?(Prism::ModuleNode)
      marker, *members = statements(node.body)
      next unless marker.is_a?(Prism::CallNode) && marker.name == :extend
      path = one(marker.arguments&.arguments.to_a, marker)
      unless !marker.receiver && !marker.block && constant_name(path) == "ActiveSupport::Concern"
        reject(marker, "expected ActiveSupport::Concern")
      end
      @concerns[owner] = concern_members(members)
      index_concern_constants(owner, node)
    end
    return {} if @concerns.empty?
    (@types.keys + @values.keys).each do |path|
      reject(nil, "ambiguous concern framework") if path.split("::").include?("ActiveSupport")
    end

    expanded, ancestry = {}, {}
    order.each do |owner|
      next unless controller?(owner)
      # Concern checks base < self and runs its block through base.class_eval.
      %w[include < class_eval inherited before_action skip_before_action rescue_from set_callback skip_callback
         _insert_callbacks _normalize_callback_options _normalize_callback_option _process_action_callbacks
         get_callbacks set_callbacks __update_callbacks reset_callbacks].each do |key|
        if @methods.key?([owner, true, key]) || @accessors.key?([owner, key])
          reject(@types[owner], "overridden concern declaration")
        end
      end
      seen = ancestry[owner] = ancestry.fetch(@parents[owner], {}).dup
      expanded[owner] = statements(@types[owner].body).flat_map do |node|
        if node.is_a?(Prism::CallNode) && node.name == :include
          include_concerns(owner, owner, node, seen)
        else
          [node]
        end
      end
    end
    @concerns.each_key do |owner|
      reject(@types[owner], "unbound concern") unless ancestry.values.any? { |seen| seen[owner] }
      @omitted[owner] = true
    end
    @types.each { |owner, node| check_boundary(node, owner.rpartition("::").first) }
    @methods.delete_if { |(owner, _, _), _| @concerns.key?(owner) }
    order.reject! { |owner| @concerns.key?(owner) }
    expanded
  end

  # Constants or nested definitions could also affect the host's own lookup.
  # Only accept instance methods, visibility, dependencies and callback DSLs.
  def concern_members(members)
    dependencies, methods, callbacks = [], [], nil
    members.each do |node|
      if node.is_a?(Prism::DefNode) && !node.receiver
        methods << node
        next
      end
      reject(node, "unsupported concern declaration") unless node.is_a?(Prism::CallNode) && !node.receiver
      case node.name
      when :include
        dependencies << node
      when :private, :protected, :public
        reject(node, "expected bare visibility") if node.arguments || node.block
      when :included
        unless !callbacks && !node.arguments && node.block.is_a?(Prism::BlockNode) && !node.block.parameters
          reject(node, "expected one parameterless included block")
        end
        callbacks = statements(node.block.body)
        callbacks.each do |call|
          unless call.is_a?(Prism::CallNode) && %i[before_action skip_before_action rescue_from].include?(call.name)
            reject(call, "unsupported included declaration")
          end
        end
      else reject(node, "unsupported concern call")
      end
    end
    [dependencies, methods, callbacks || []]
  end

  def index_concern_constants(owner, node)
    if node.is_a?(Prism::ConstantReadNode) || node.is_a?(Prism::ConstantPathNode)
      @concern_scopes[node] = owner
    end
    node.compact_child_nodes.each { |child| index_concern_constants(owner, child) }
  end

  # Ruby processes one include's arguments right to left. Active Support
  # installs the dependencies before evaluating the host's included block.
  def include_concerns(owner, scope, node, seen)
    args = node.arguments&.arguments.to_a
    reject(node, "expected static include") if node.receiver || node.block || args.empty?
    args.reverse.flat_map do |arg|
      source = constant(scope, arg)
      reject(arg, "expected a controller concern") unless @concerns.key?(source)
      reject(arg, "cyclic concern dependency") if seen[source] == :visiting
      next [] if seen[source]
      seen[source] = :visiting
      dependencies, methods, callbacks = @concerns.fetch(source)
      members = dependencies.flat_map { |dep| include_concerns(owner, source, dep, seen) }
      methods.each do |method|
        key = method.name.to_s
        reject(method, "conflicting concern method") if lookup(owner, false, key)
        @methods[[owner, false, key]] = @methods.fetch([source, false, key])
      end
      seen[source] = :included
      members + methods + callbacks
    end
  end
end
