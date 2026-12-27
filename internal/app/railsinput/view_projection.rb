# The input is a parsed Jbuilder plan. Only a direct field projection
# can be lowered to SQL columns and the existing positional JSON encoder.
class ViewProjection
  include Syntax

  # These names belong to the Action View rendering context. Assigning
  # a record there can replace the renderer or lose the record itself.
  RESERVED = %i[@lookup_context @view_renderer @current_template @view_flow
                @output_buffer @virtual_path @view_context_class @original_config].freeze

  def initialize(input, route, framework)
    @input, @route, @framework = input, route, framework
  end

  def compile(assignment, options, relation, guarded:)
    formats = options["formats"]
    unless @framework == ActionController::Base && options.keys.sort == %w[formats layout] &&
        options["layout"].is_a?(Prism::FalseNode) && formats.is_a?(Prism::ArrayNode) &&
        formats.elements.one? && formats.elements.first.is_a?(Prism::SymbolNode) &&
        name(formats.elements.first) == "json"
      raise Unsupported, "expected a layout-free JSON template"
    end
    unless assignment.is_a?(Prism::InstanceVariableWriteNode) &&
        !RESERVED.include?(assignment.name) && assignment.name.to_s.match?(/\A@[a-z]\w*\z/)
      raise Unsupported, "expected a view instance variable"
    end

    file = @route.fetch("target").tr("#", "/") + ".json.jbuilder"
    view = template(file)
    source = assignment.name.to_s
    kind = %w[array collection].include?(view["op"]) ? "list" : "one"
    raise Unsupported, "expected a guarded record or an unguarded collection" unless guarded == (kind == "one")
    if %w[array collection partial].include?(view["op"])
      raise Unsupported, "unrelated template variable" unless view["path"] == [source]
      source = view.fetch("local")
      view = view["item"] || template(view.fetch("view"))
    end
    mapping = columns(view, source)
    query = relation.compile(assignment.value, {}, mapping:)
    raise Unsupported, "template and relation cardinality differ" unless kind == query[:kind]
    query
  end

  private

  def template(file)
    view = @input.dig("templates", "views", file)
    unless view && @input.dig("templates", "needs", file) == {}
      raise Unsupported, "missing, ambiguous or unsupported JSON template"
    end
    view
  end

  def columns(view, source)
    raise Unsupported, "expected a record projection" unless view["op"] == "object"
    require "active_record"
    view.fetch("fields").transform_values do |node|
      path = node["path"]
      unless node["op"] == "lookup" && path.size == 2 && path.first == source
        raise Unsupported, "expected direct column reads"
      end
      key = path.last
      if key != "id" && (ActiveRecord::Base.method_defined?(key) || ActiveRecord::Base.private_method_defined?(key))
        raise Unsupported, "column conflicts with a model method"
      end
      key
    end
  end
end
