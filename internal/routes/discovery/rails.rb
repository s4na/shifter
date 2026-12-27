# frozen_string_literal: true

require "json"
require "prism"
require "action_dispatch"
require "active_support/core_ext/string/inflections"

# Only this parser's own blocks run. The application's AST supplies data, never
# calls, constants, blocks, regular expressions or interpolated strings.
class RouteReader
  include RouteRedirects
  include RackReplies
  include RouteSegments

  FILE = "config/routes.rb"
  VERBS = %i[get post put patch delete options head].freeze
  ENDPOINTS = ((VERBS - [:head]) + %i[match root]).freeze
  SCOPES = %i[namespace scope defaults controller collection member new nested shallow].freeze
  RESOURCES = %i[resources resource].freeze
  # Named URL generation consumes these keys before substituting route
  # segments. A path that accepts a request need not work in reverse.
  URL_OPTIONS = (ActionDispatch::Routing::RouteSet::RESERVED_OPTIONS +
                 %i[format path_params _recall]).map { |key| ":#{key}" }.freeze
  OPTIONS = %i[to as controller action via on path module param only except
               path_names shallow shallow_path shallow_prefix format defaults constraints].freeze

  def initialize(production)
    @production = production
    @set = ActionDispatch::Routing::RouteSet.new
    @mapper = ActionDispatch::Routing::Mapper.new(@set)
    @redirects = {}
    @extensions = {}
    @rack = {}
    @replies = {}
    @lines = []
    @numeric = {}
    @routes = []
    @named_paths = {}
    @issues = []
    @declarations = 0
  end

  def read(program)
    program.statements.body.each do |call|
      if call.is_a?(Prism::CallNode) && call.receiver&.slice == "Rails.application.routes" &&
          call.name == :draw && !call.arguments && plain_block?(call.block)
        visit(call.block.body)
      else
        issue(call.location.start_line, "expected Rails.application.routes.draw")
      end
    end
    @set.routes.each_with_index { |route, i| record(route, @lines.fetch(i), i) }
    paths = standard_helpers(program)
    { production: @production, routes: @routes, issues: @issues, named_paths: paths, rack: @replies }
  end

  private

  # A direct helper can replace an outbound URL without registering an
  # inbound route. Check conditional declarations even when visit skips them.
  def standard_helpers(program)
    rejected, pending = [], [program]
    while (node = pending.pop)
      pending.concat(node.compact_child_nodes)
      next unless node.is_a?(Prism::CallNode) && node.name == :direct
      arg = node.arguments&.arguments&.first
      return {} unless arg.is_a?(Prism::SymbolNode) || arg.is_a?(Prism::StringNode)
      rejected << arg.unescaped
    end
    @named_paths.except(*rejected)
  end

  def issue(line, reason)
    @issues << { file: FILE, line:, reason: }
  end

  def plain_block?(block)
    block.is_a?(Prism::BlockNode) && !block.parameters &&
      (block.body.nil? || block.body.is_a?(Prism::StatementsNode))
  end

  def literal(node)
    case node
    when Prism::StringNode, Prism::SymbolNode
      # Escapes can produce invalid bytes in otherwise valid source.
      # Reject before the mapper sees this declaration or mutates its routes.
      value = node.unescaped
      unless value.ascii_only? || (value.encoding == Encoding::UTF_8 && value.valid_encoding?)
        raise RouteSyntaxError, "expected UTF-8 route literal"
      end
      node.is_a?(Prism::SymbolNode) ? value.to_sym : value
    when Prism::TrueNode then true
    when Prism::FalseNode then false
    when Prism::NilNode then nil
    when Prism::IntegerNode then node.value
    when Prism::ArrayNode then node.elements.map { |item| literal(item) }
    when Prism::HashNode, Prism::KeywordHashNode
      node.elements.to_h do |pair|
        raise RouteSyntaxError, "dynamic route options" unless pair.is_a?(Prism::AssocNode)
        [literal(pair.key), literal(pair.value)]
      end
    else
      raise RouteSyntaxError, "nonliteral route argument"
    end
  end

  def check_defaults(values)
    unless values.is_a?(Hash) && values.all? { |key, val|
      key.is_a?(Symbol) && key.match?(/\A[a-zA-Z_]\w*\z/) && !%i[controller action].include?(key) &&
        ((val.is_a?(Symbol) && val.match?(/\A[a-zA-Z_]\w*\z/)) ||
         (val.is_a?(String) && val.valid_encoding? && !val.match?(/\p{Cc}|\A[[:space:]]*\z/)))
    }
      raise RouteSyntaxError, "unsupported route defaults"
    end
  end

  def arguments(call)
    nodes = call.arguments&.arguments.to_a.dup
    options = {}
    if nodes.last.is_a?(Prism::KeywordHashNode)
      options = route_options(nodes.pop, call.name)
    end
    args = nodes.map { |node| literal(node) }
    unless args.all? { |v| v.is_a?(String) || v.is_a?(Symbol) }
      raise RouteSyntaxError, "unsupported positional argument"
    end
    if call.name == :defaults
      raise RouteSyntaxError, "expected keyword defaults" unless args.empty?
      check_defaults(options)
      return [args, options]
    end
    paths = options.keys.grep(String)
    unless paths.empty? || (ENDPOINTS.include?(call.name) && paths.one? && args.empty?)
      raise RouteSyntaxError, "ambiguous route mapping"
    end
    unless (options.keys - paths - OPTIONS).empty?
      raise RouteSyntaxError, "unsupported option or constraint"
    end
    if options.key?(:on) && !%i[member collection new].include?(options[:on])
      raise RouteSyntaxError, "unsupported route scope"
    end
    if options.key?(:via) && !Array(options[:via]).all? { |v| VERBS.include?(v.to_s.downcase.to_sym) }
      raise RouteSyntaxError, "unsupported HTTP method"
    end
    if options.key?(:format) && options[:format] != false
      raise RouteSyntaxError, "explicit format constraint"
    end
    check_constraints(options)
    check_defaults(options[:defaults]) if options.key?(:defaults)
    [args, options]
  end

  def visit(statements, collections: true)
    statements&.body&.each do |call|
      # Multiple resource names in nested blocks can expand exponentially.
      @declarations += 1
      abort "too many route declarations" if @declarations > 20_000
      line = call.location.start_line
      if @production && (call.is_a?(Prism::IfNode) || call.is_a?(Prism::UnlessNode))
        visit(production_branch(call), collections:)
        next
      end
      unless call.is_a?(Prism::CallNode) && !call.receiver
        issue(line, "conditional or dynamic route declaration")
        next
      end
      expand(call, line, collections:)
    rescue RouteSyntaxError => error
      issue(line, error.message)
    end
  end

  # Only match an exact, unqualified environment test. The converter's
  # own environment never controls which branches appear in the output.
  def production_branch(node)
    test = node.predicate
    unless test.is_a?(Prism::CallNode) && %w[Rails.env.production? Rails.env.development? Rails.env.test?].include?(test.slice)
      raise RouteSyntaxError, "unsupported environment condition"
    end
    active = test.name == :production?
    if node.is_a?(Prism::UnlessNode)
      active = !active
      other = node.respond_to?(:else_clause) ? node.else_clause : node.consequent
    else
      other = node.respond_to?(:subsequent) ? node.subsequent : node.consequent
    end
    if !other || other.is_a?(Prism::ElseNode)
      return active ? node.statements : other&.statements
    end
    raise RouteSyntaxError, "unsupported environment branch"
  end

  def expand(call, line, collections:)
    name = call.name
    return if %i[direct resolve].include?(name)
    unless ENDPOINTS.include?(name) || SCOPES.include?(name) || RESOURCES.include?(name)
      raise RouteSyntaxError, "unsupported route macro"
    end
    if (call.block && (!plain_block?(call.block) || ENDPOINTS.include?(name))) ||
        (!call.block && SCOPES.include?(name))
      raise RouteSyntaxError, "unsupported route block"
    end
    if collections && (candidate = CollectionRedirect.new.read(call))
      return collection_redirect(candidate, line)
    end
    args, options = arguments(call)
    first = @set.routes.size
    if call.block
      allow = collections && CollectionRedirect.simple_scope?(name, args, options)
      @mapper.public_send(name, *args, **options) { visit(call.block.body, collections: allow) }
    else
      @mapper.public_send(name, *args, **options)
      digits = options.fetch(:constraints, {}).select { |_, value| value == DIGITS }.keys
      (first...@set.routes.size).each { |i| @numeric[i] = digits } if digits.any?
    end
    # Child declarations already marked their own routes, including those
    # declared before the default resource routes.
    (first...@set.routes.size).each { |i| @lines[i] ||= line }
  rescue ArgumentError, TypeError, NoMethodError
    abort "#{FILE}:#{line}: invalid route declaration"
  end

  # Ask the mapper to expand only the independent collection path. One
  # literal stands in for the extension while resolving outer scopes. Keep
  # the complete allowlist on this endpoint, never on the parent or siblings.
  def collection_redirect(candidate, line)
    endpoint = redirect_endpoint(candidate.destination)
    @extensions[endpoint] = candidate.extensions
    first = @set.routes.size
    @mapper.resources(candidate.resource, path: candidate.path, only: []) do
      @mapper.collection do
        @mapper.get(candidate.segment, to: endpoint, constraints: { format: candidate.extensions.first })
      end
    end
    abort "#{FILE}:#{line}: ambiguous collection expansion" unless @set.routes.size == first + 1
    @lines[first] = candidate.line
    issue(line, "resource member constraint needs review")
    candidate.omitted.each { |node| issue(node.location.start_line, "untranslated resource sibling") }
  end

  def extension?(value)
    (value.is_a?(String) || value.is_a?(Symbol)) && value.to_s.match?(/\A[A-Za-z0-9_]+\z/)
  end

  def record(route, line, route_index)
    spec = route.path.spec.to_s
    path = spec.delete_suffix("(.:format)")
    style = spec == path ? "rails-no-format" : "rails"
    if route.segment_keys.uniq.size != route.segment_keys.size
      return issue(line, "duplicate path parameter")
    end
    verbs = route.verb.split("|")
    controller, action = route.defaults.values_at(:controller, :action)
    redirect = @redirects[route.app.app] if route.app.respond_to?(:app)
    rack = @rack[route.app.app] if route.app.respond_to?(:app)
    if ((!controller || !action) && !redirect && !rack) || !(route.segment_keys & %i[controller action]).empty?
      return issue(line, "dynamic target")
    end
    if rack && (controller || action || verbs != ["GET"])
      return issue(line, "unresolved Rack binding")
    end
    if redirect
      key = redirect.split(":", 4)[3]
      if controller || action || verbs != ["GET"] || (key && !path.split("/").include?(":#{key}"))
        return issue(line, "unresolved redirect binding")
      end
    end
    if verbs.empty? || path.match?(/[()]/) || path.match?(%r{\*[^/]+/}) || mixed_segment?(path)
      return issue(line, "unsupported route pattern")
    end
    # A scope can have a format constraint without a suffix (for example
    # a root route). That is a request constraint, not a path requirement.
    extension = route.path.requirements[:format]
    alternatives = @extensions[route.app.app] if redirect
    if alternatives && (route.segment_keys != [:format] || extension != alternatives.first ||
        !FIXED_PATH.match?(path) || route.path.requirements.keys != [:format])
      return issue(line, "expected an independent collection path")
    end
    if !route.constraints.empty? || extension && (style != "rails" || !extension?(extension))
      return issue(line, "unsupported request or format constraint")
    end
    segments = route.path.requirements.select { |_, value| value == WHOLE_SEGMENT }
    if segments.any?
      unless style == "rails-no-format" && route.segment_keys == segments.keys &&
          route.segment_keys.all? { |key| path.split("/").include?(":#{key}") }
        return issue(line, "unsupported mixed segment constraints")
      end
      style = "go"
    end
    # Action Dispatch merges nested defaults at registration time.
    defaults = route.defaults.except(:controller, :action)
    check_defaults(defaults)
    values = defaults.transform_values { |v| { value: v.to_s, symbol: v.is_a?(Symbol) } }
    digits = digit_segments(route, path, @numeric.fetch(route_index, []))
    remember_path(route.name, path) if defaults.empty? && !extension && digits.empty?
    if rack
      name = "rack:#{@replies.size}"
      @replies[name] = rack
    end
    verbs.each do |method|
      row = { method:, path:, target: name || redirect || "#{controller}##{action}", file: FILE, line:, path_style: style }
      row[:defaults] = values unless values.empty?
      row[:digits] = digits unless digits.empty?
      if alternatives
        row[:extensions] = alternatives
      elsif extension
        row[:extension] = extension.to_s
      end
      @routes << row
    end
  rescue RouteSyntaxError => error
    issue(line, error.message)
  end

  # Support one whole parameter at most. A value for it must be supplied
  # by the caller. Never call a URL helper from the source application.
  def remember_path(name, path)
    return unless name&.match?(/\A[a-z]\w*\z/) && path.count(":") <= 1
    return unless path == "/" || path.split("/", -1).drop(1).all? { |part|
      part.match?(/\A(?:[a-zA-Z0-9_-]+|:[a-zA-Z_]\w*)\z/) && !URL_OPTIONS.include?(part)
    }
    @named_paths[name.to_s] = path
  end
end

source, production, rules = JSON.parse(STDIN.read)
StaticInflections.read(rules) unless rules.to_s.empty?
result = Prism.parse(source)
abort "config/routes.rb:#{result.errors.first.location.start_line}: syntax error" unless result.success?
puts JSON.generate(RouteReader.new(production).read(result.value))
