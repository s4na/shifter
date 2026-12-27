class Actions
  include Syntax

  def initialize(input, files, framework)
    @input = input
    @classes = Declarations.new(files)
    @locked = framework && framework.fetch("locked")
    @health = Health.new(framework, files) if framework && !framework.fetch("routes").empty?
  end

  def read
    endpoints, issues = [], []
    Array(@input.dig("routes", "routes")).each_with_index do |route, index|
      file, line = route.values_at("file", "line")
      if (reply = @input.dig("rack", route.fetch("target")))
        endpoints << reply.merge(route:, kind: "text")
        next
      end
      if route.fetch("target").match?(%r{\Aredirect:\d{3}:/[^#]+\z})
        raise Unsupported, "unverified Rails redirect version in Gemfile.lock" unless @locked
        endpoints << { route:, kind: "rails_redirect", status: route.fetch("target").split(":")[1].to_i }
        next
      end
      if @health&.match?(index)
        endpoints << @health.endpoint(index, route)
        next
      end
      writing = %w[POST PUT PATCH DELETE].include?(route["method"])
      raise Unsupported, "unsupported HTTP method" unless writing || route["method"] == "GET"
      path, action = route.fetch("target").split("#", 2)
      raise Unsupported, "unknown controller target" unless path && action
      file, method, helpers, framework, loader = @classes.controller(path, action, writing:)
      line = method.location.start_line
      endpoint = if writing
        raise Unsupported, "unexpected loader before create" if route["method"] == "POST" && loader.any?
        RecordWrite.new(@classes, @input, route, file, helpers).compile(loader + statements(method.body))
      else
        RecordRead.new(@classes, @input, route, framework).compile(loader, method.body)
      end
      if %w[list one json].include?(endpoint[:kind])
        endpoint[:content_type] = "application/json; charset=utf-8"
      end
      endpoints << endpoint.merge(route:)
    rescue Unsupported => error
      issues << { file:, line:, reason: error.message }
    end
    { endpoints:, issues: }
  end
end

puts JSON.generate(Actions.new(*JSON.parse(STDIN.read)).read)
