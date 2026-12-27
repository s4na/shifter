# Resolve only direct methods. Inheritance, callbacks and authorization
# remain the responsibility of a required around hook on every action.
class ControllerPlans
  include Syntax

  def read(files, pending, replies, filters)
    @index = ControllerIndex.new(files)
    @filters = Array(filters)
    @replies = Array(replies).to_h { |reply| [reply.fetch("key"), reply] }
    @plans, @issues = {}, []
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

  def resolve(binding, route)
    path, action = binding.last.split("#", 2)
    raise Unsupported, "expected a controller action" unless action
    controller = ActiveSupport::Inflector.camelize(path) + "Controller"
    file, methods, visible = @index.lookup(controller)
    method = methods[action]
    unless method && visible[action] && !method.parameters && method.body
      raise Unsupported, "expected a public action without arguments and with explicit statements"
    end
    helpers = filter_helpers(methods, file)
    source = [file, method.location.start_offset]
    @plans[source] ||= ActionSteps.new(file, @replies, helpers).plan(method)
    @plans.fetch(source).fetch(:bindings) << binding
  rescue Unsupported => error
    issue(route, error.message)
  end

  # Hints only. A matching filter does not establish where request values
  # come from or when it is safe to read or mutate application state.
  def filter_helpers(methods, file)
    by_name = @filters.select { |f| f["file"] == file }.group_by { |f| f["method"] }
    by_name.each_with_object({}) do |(name, candidates), result|
      m = methods[name]
      next unless m && !m.parameters && m.body.is_a?(Prism::StatementsNode) && m.body.body.one? && candidates.one?
      call = m.body.body.first
      next unless call.is_a?(Prism::CallNode) && %i[permit expect].include?(call.name)
      filter = candidates.first
      result[name] = filter["name"] if call.location.start_line == filter["line"]
    end
  end
end

puts JSON.generate(ControllerPlans.new.read(*JSON.parse(STDIN.read)))
