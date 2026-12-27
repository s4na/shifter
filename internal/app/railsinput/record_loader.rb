# Only a direct, unconditional read can be combined with the action.
# Scheduling uses the same registration rules as the partial project.
class RecordLoader
  include Syntax

  def initialize(file, action)
    @file = file
    @sequence = Sequence.new(action)
    @targets = []
  end

  def register(call)
    args = arguments(call).dup
    if args.last.is_a?(Prism::KeywordHashNode)
      options = pairs(args.pop, options: true)
      raise Unsupported, "conditional record loader" unless (options.keys - %w[only except]).empty?
      options.each_value do |value|
        items = value.is_a?(Prism::ArrayNode) ? value.elements : [value]
        @targets.concat(items.map { |entry| name(entry) })
      end
    end
    @sequence.read(@file, call)
  end

  def resolve(methods, helpers, writing:)
    unless (@targets - methods.keys.map(&:to_s)).empty?
      raise Unsupported, "unknown action in callback selection"
    end
    steps = @sequence.steps
    return [] if steps.empty?
    step = single(steps)
    helper = helpers[step[:method].to_sym]
    raise Unsupported, "expected a private loader" unless helper && !helper.parameters
    body = statements(helper.body)
    first = body.first
    unless first.is_a?(Prism::InstanceVariableWriteNode) && first.name.to_s.match?(/\A@[a-z]\w*\z/) &&
        !%i[@params @request @response].include?(first.name) && first.value.is_a?(Prism::CallNode)
      raise Unsupported, "expected a record assignment"
    end
    return body if body.one?
    unless !writing && body.size == 2 && missing?(body.last, first)
      raise Unsupported, "unexpected loader effects"
    end
    body
  end

  private

  def missing?(node, assignment)
    return false unless node.is_a?(Prism::UnlessNode) && local?(node.predicate, assignment)
    alternative = node.respond_to?(:else_clause) ? node.else_clause : node.consequent
    !alternative && statements(node.statements).one?
  end
end
