# Resolve only direct methods. Inheritance, callbacks and authorization
# remain the responsibility of a required around hook on every action.
class ControllerPlans
  include Syntax

  def read(files, pending, replies, filters)
    @classes = Hash.new { |h, key| h[key] = [] }
    @filters = Array(filters)
    @replies = Array(replies).to_h { |reply| [reply.fetch("key"), reply] }
    files.each do |file, text|
      tree = Prism.parse(text)
      abort "#{file}:#{tree.errors.first.location.start_line}: syntax error" unless tree.success?
      collect(file, tree.value.statements, "")
    end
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

  def collect(file, body, prefix)
    return unless body.is_a?(Prism::StatementsNode)
    body.body.each do |node|
      next unless node.is_a?(Prism::ClassNode) || node.is_a?(Prism::ModuleNode)
      path = node.constant_path.slice
      next unless path.match?(/\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/)
      name = path.start_with?("::") ? path.delete_prefix("::") : prefix + path
      if node.is_a?(Prism::ClassNode)
        @classes[name] << [file, node]
      else
        collect(file, node.body, name + "::")
      end
    end
  end

  def issue(route, reason)
    @issues << { file: route["file"], line: route["line"], reason: }
  end

  def resolve(binding, route)
    path, action = binding.last.split("#", 2)
    raise Unsupported, "expected a controller action" unless action
    controller = ActiveSupport::Inflector.camelize(path) + "Controller"
    declarations = @classes[controller]
    raise Unsupported, "missing or ambiguous controller" unless declarations.one?
    file, node = declarations.first
    raise Unsupported, "expected a controller superclass" unless node.superclass
    method, helpers = methods_for(statements(node.body), action, file)
    source = [file, method.location.start_offset]
    @plans[source] ||= ActionSteps.new(file, @replies, helpers).plan(method)
    @plans.fetch(source).fetch(:bindings) << binding
  rescue Unsupported => error
    issue(route, error.message)
  end

  def methods_for(body, action, file)
    methods, hidden = {}, []
    visible = true
    body.each do |node|
      if node.is_a?(Prism::CallNode) && !node.receiver
        case node.name
        when :private, :protected, :public
          args = arguments(node)
          if args.empty?
            visible = node.name == :public
          elsif node.name != :public
            hidden.concat(args.map { |a| a.is_a?(Prism::DefNode) ? a.name.to_s : name(a) })
          end
        when :define_method, :alias_method, :remove_method, :undef_method
          raise Unsupported, "dynamic controller methods"
        end
      elsif node.is_a?(Prism::DefNode) && !node.receiver
        key = node.name.to_s
        raise Unsupported, "duplicate controller method" if methods.key?(key)
        methods[key] = node
        hidden << key unless visible
      end
    end
    method = methods[action]
    unless method && !hidden.include?(action) && !method.parameters && method.body
      raise Unsupported, "expected a public action without arguments and with explicit statements"
    end
    [method, filter_helpers(methods, file)]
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
