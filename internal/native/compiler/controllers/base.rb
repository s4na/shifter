# A browser controller can run Rails hooks that the API runtime lacks.
# Inspect the installed framework's method names, never the input application.
module BaseControllers
  attr_writer :request_methods, :available_views

  def used_views
    @used_views ||= []
  end

  private

  def check_base_declarations(owner, members)
    require "action_controller"
    framework = ActionController::Base
    check_base_parent(owner)
    members.each do |node|
      check_base_state(node) if node.is_a?(Prism::DefNode) || node.is_a?(Prism::CallNode)
      case node
      when Prism::DefNode
        if node.receiver || framework.method_defined?(node.name) || framework.private_method_defined?(node.name)
          reject(node, "unsupported browser controller override")
        end
      when Prism::CallNode
        reject(node, "unsupported browser controller accessor") if node.name == :thread_mattr_accessor
        if node.name == :rescue_from && node.block.is_a?(Prism::BlockNode) && !explicit_reply?(node.block.body)
          reject(node, "expected explicit rescue response")
        end
      end
    end
  rescue LoadError
    reject(@types[owner], "Action Pack is required to check browser controllers")
  end

  # Rails keeps the response body and forgery verification state in @_ fields.
  # Action View also copies controller assigns into an initialized view.
  # Inlining a partial must not bypass a replacement renderer or context.
  VIEW_STATE = %i[@view_renderer @lookup_context @output_buffer @virtual_path @current_template @view_flow].freeze

  def check_base_state(node)
    if node.respond_to?(:name) && (node.name.to_s.start_with?("@_") || VIEW_STATE.include?(node.name))
      reject(node, "unsupported browser controller state")
    end
    node.compact_child_nodes.each { |child| check_base_state(child) }
  end

  # A local ActionController constant can hide the framework superclass.
  def check_base_parent(owner)
    node = @types.fetch(owner).superclass
    scope = @enclosing.fetch(owner).delete_suffix("::")
    until scope.empty?
      parent = scoped_constant(scope, constant_name(node), node)
      return if parent == @parents[owner]
      reject(node, "ambiguous controller superclass") if parent
      scope = @enclosing.fetch(scope).delete_suffix("::")
    end
  end

  def check_base_verbs(binding, owner)
    # A single action may have both read and write registrations. Never
    # compile a write without Rails' request forgery protection.
    verbs = (@request_methods || {}).fetch(binding, [])
    unless verbs.is_a?(Array) && !verbs.empty? && (verbs - %w[GET HEAD]).empty?
      reject(@types[owner], "browser controllers require GET or HEAD")
    end
  end

  def check_base_action(binding, owner, method)
    check_base_verbs(binding, owner)
    reject(method, "unsupported browser action default") unless no_reply_or_return?(method.parameters)
    return if explicit_reply?(method.body)
    unless implicit_view?(binding, owner, method.body)
      reject(method, "expected explicit browser controller response or a supported HTML template")
    end
    used_views << binding
  end

  # Rails can include any *Helper in its view context. Inlining a render
  # must not bypass an application definition of render or its dependencies.
  def standard_view_context?
    return false unless defined?(ActionView::Base)
    @types.none? do |name, node|
      next true if name == "ActionView" || name.start_with?("ActionView::")
      next false unless node.is_a?(Prism::ModuleNode) && name.end_with?("Helper")
      statements(node.body).any? do |member|
        case member
        when Prism::DefNode
          member.receiver || ActionView::Base.method_defined?(member.name) ||
            ActionView::Base.private_method_defined?(member.name)
        when Prism::CallNode then !%i[private protected public].include?(member.name)
        end
      end
    end
  end

  def implicit_view?(binding, owner, body)
    return false unless @available_views&.key?(binding) && standard_view_context?
    path = binding.partition("#").first
    return false unless ActiveSupport::Inflector.underscore(owner.delete_suffix("Controller")) == path
    chain = lineage(owner)
    return false if @available_views[binding] && !chain.include?("ApplicationController")
    # Rails can search outside views/layouts for these controller paths.
    return false if chain.any? { |name| ActiveSupport::Inflector.underscore(name).match?(%r{(?:^|/)layouts}) }
    return true unless body
    body.is_a?(Prism::StatementsNode) && no_reply_or_return?(body) && body.body.all? do |node|
      node.is_a?(Prism::InstanceVariableWriteNode) || node.is_a?(Prism::LocalVariableWriteNode)
    end
  end

  # Require a terminal response on both branches. The emitter checks each
  # call's arguments. An earlier return can bypass even an unconditional reply.
  def explicit_reply?(node)
    case node
    when Prism::StatementsNode
      node.body[0...-1].all? { |part| no_reply_or_return?(part) } && explicit_reply?(node.body.last)
    when Prism::IfNode, Prism::UnlessNode
      no_reply_or_return?(node.predicate) && explicit_reply?(node.statements) && explicit_reply?(alternative(node))
    when Prism::ElseNode then explicit_reply?(node.statements)
    when Prism::ParenthesesNode then explicit_reply?(node.body)
    when Prism::ReturnNode
      args = node.arguments&.arguments.to_a
      args.one? && explicit_reply?(args.first)
    when Prism::CallNode
      !node.receiver && !node.block && %i[render head].include?(node.name) && no_reply_or_return?(node.arguments)
    else false
    end
  end

  def no_reply_or_return?(node)
    return true unless node
    return false if node.is_a?(Prism::ReturnNode)
    return false if node.is_a?(Prism::CallNode) && !node.receiver && %i[render head].include?(node.name)
    node.compact_child_nodes.all? { |child| no_reply_or_return?(child) }
  end
end
