# Resolve only direct methods. Inheritance, callbacks and authorization
# remain the responsibility of a required around hook on every action.
class ControllerPlans
  include Syntax

  def read(files, pending, replies, filters, views)
    @views = Array(views).to_h { |name| [name, true] }
    @index = ControllerIndex.new(files)
    @filters = Array(filters)
    @replies = Array(replies).to_h { |reply| [reply.fetch("key"), reply] }
    @plans, @issues = {}, []
    @routes = Array(pending).group_by { |r| action_key(r.fetch("target")) }
    Array(pending).group_by { |r| r.values_at("method", "path", "target") }.each do |binding, routes|
      if routes.one?
        resolve(binding, routes.first)
      else
        routes.each { |r| issue(r, "ambiguous route binding") }
      end
    end
    { flows: @plans.values, issues: @issues }
  end

  private

  # A hand-written step may change the eventual status, headers or body.
  # Never offer a fixed response after direct access to that state.
  RESPONSE_CALLS = %i[response response= response_body response_body= headers headers=
                      status= content_type= media_type= location= send_data send_file].freeze

  def touches_response?(node, except = nil)
    return false if !node || node.equal?(except)
    return true if node.is_a?(Prism::CallNode) && RESPONSE_CALLS.include?(node.name)
    return true if node.respond_to?(:write_name) && RESPONSE_CALLS.include?(node.write_name)
    return true if node.respond_to?(:name) && node.name.to_s.match?(/\A@(?:_|response|headers)/)
    node.compact_child_nodes.any? { |child| touches_response?(child, except) }
  end

  def tail_for(method, methods, definitions, manual)
    tail = ActionTail.new(method, methods, definitions)
    if tail.header
      # Exempt only this exact set_header statement. No other access to
      # the response is safe to combine with a generated body.
      tail unless touches_response?(method.body, tail.header)
    elsif !manual && tail.target && !touches_response?(tail.target.body)
      tail
    end
  end

  def issue(route, reason)
    @issues << { file: route["file"], line: route["line"], reason: }
  end

  def action_key(target)
    path, action = target.split("#", 2)
    [ActiveSupport::Inflector.camelize(path.to_s) + "Controller", action]
  end

  def resolve(binding, route)
    controller, action = action_key(binding.last)
    raise Unsupported, "expected a controller action" unless action
    mixed = false
    file, methods, visible, review, definitions = @index.lookup(controller) do |klass|
      mixed ||= statements(klass.body).any? { |n| local_call?(n) && %i[include prepend].include?(n.name) }
    end
    method = methods[action]
    view_path = ActiveSupport::Inflector.underscore(controller.delete_suffix("Controller"))
    manual = touches_response?(method&.body)
    views = ViewSites.for_controller(manual ? {} : @views, view_path, action, @index, controller)
    unless method && visible[action] && !method.parameters && (method.body || views.implicit)
      raise Unsupported, "expected a public action without arguments and with statements or a known JSON view"
    end
    source = [file, method.location.start_offset]
    @plans[source] ||= begin
      sites = FilterSites.new(@filters, file, action, methods, definitions)
      paths = PathSites.new(@routes.fetch([controller, action]), method, definitions)
      tail = tail_for(method, methods, definitions, manual) unless mixed || review
      ActionSteps.new(file, @replies, sites, paths, views).plan(method, manual_reply: manual, tail:)
    end
    @plans.fetch(source).fetch(:bindings) << binding
  rescue Unsupported => error
    issue(route, error.message)
  end
end

puts JSON.generate(ControllerPlans.new.read(*JSON.parse(STDIN.read)))
