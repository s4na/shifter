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
    file, methods, visible, _, definitions = @index.lookup(controller)
    method = methods[action]
    view_path = ActiveSupport::Inflector.underscore(controller.delete_suffix("Controller"))
    views = ViewSites.for_controller(@views, view_path, action, @index, controller, method)
    unless method && visible[action] && !method.parameters && (method.body || views.implicit)
      raise Unsupported, "expected a public action without arguments and with statements or a known JSON view"
    end
    source = [file, method.location.start_offset]
    @plans[source] ||= begin
      sites = FilterSites.new(@filters, file, action, methods, definitions)
      paths = PathSites.new(@routes.fetch([controller, action]), method, definitions)
      ActionSteps.new(file, @replies, sites, paths, views).plan(method)
    end
    @plans.fetch(source).fetch(:bindings) << binding
  rescue Unsupported => error
    issue(route, error.message)
  end
end

puts JSON.generate(ControllerPlans.new.read(*JSON.parse(STDIN.read)))
