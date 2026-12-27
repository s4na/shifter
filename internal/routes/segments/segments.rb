# Compare source spellings, never compile a regular expression from the app.
module RouteSegments
  WHOLE_SEGMENT = %r{[^/]+}
  DIGITS = /[0-9]+/

  private

  def segment_constraints(node, verb)
    return literal(node) unless verb == :scope || self.class::ENDPOINTS.include?(verb)
    values = {}
    node.elements.each do |pair|
      raise RouteSyntaxError, "dynamic segment constraints" unless pair.is_a?(Prism::AssocNode)
      key = literal(pair.key)
      unless key.is_a?(Symbol) && key.match?(/\A[a-zA-Z_]\w*\z/) &&
          !%i[controller action].include?(key) && !values.key?(key)
        raise RouteSyntaxError, "invalid segment constraint key"
      end
      pattern = pair.value
      values[key] = if key == :format || !pattern.is_a?(Prism::RegularExpressionNode)
        literal(pattern)
      elsif verb == :scope && pattern.slice == '%r{[^/]+}'
        WHOLE_SEGMENT
      elsif verb != :scope && ['/\\d+/', '/[0-9]+/'].include?(pattern.slice)
        DIGITS
      else
        raise RouteSyntaxError, "unsupported segment constraint"
      end
    end
    values
  end

  def check_constraints(options)
    return unless options.key?(:constraints)
    values = options[:constraints]
    if values.is_a?(Hash) && values.values == [WHOLE_SEGMENT]
      raise RouteSyntaxError, "expected format: false for segment" unless options[:format] == false
    elsif !values.is_a?(Hash) || values.empty? || !values.all? { |key, v| key == :format ? extension?(v) : v == DIGITS }
      raise RouteSyntaxError, "expected a literal format or a numeric path constraint"
    end
  end

  def mixed_segment?(path)
    path.split("/").any? do |part|
      part.match?(/[:*]/) && !part.match?(/\A(?:[a-zA-Z0-9_~@-]*:|\*)[a-zA-Z_]\w*\z/)
    end
  end

  def digit_segments(route, path, expected)
    keys = route.path.requirements.select { |_, requirement| requirement == DIGITS }.keys
    raise RouteSyntaxError, "unresolved numeric constraint" unless keys.sort == expected.sort
    unless keys.empty?
      parts = path.split("/")
      raise RouteSyntaxError, "expected a whole numeric segment" unless keys.all? { |key| parts.include?(":#{key}") }
    end
    keys
  end
end
