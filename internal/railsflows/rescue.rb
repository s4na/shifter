# Only method-level rescue clauses with explicit class names are eligible.
# Keep declaration order. Class lookup and matching belong to the caller.
class RescueClauses
  attr_reader :body

  def initialize(body)
    @body = body
    @clauses = []
    return unless body.is_a?(Prism::BeginNode)
    if body.begin_keyword_loc || !body.rescue_clause || body.else_clause || body.ensure_clause
      raise Unsupported, "expected method-level rescue without else or ensure"
    end
    @body = body.statements
    raise Unsupported, "empty protected body" unless @body
    clause = body.rescue_clause
    while clause
      @clauses << clause
      clause = clause.respond_to?(:subsequent) ? clause.subsequent : clause.consequent
    end
  end

  def any?
    @clauses.any?
  end

  def compile
    @clauses.map do |clause|
      names = clause.exceptions.map(&:slice)
      if names.empty? || names.any? { |n| !n.match?(/\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/) }
        raise Unsupported, "expected explicit rescue class names"
      end
      ref = clause.reference
      if ref && !ref.is_a?(Prism::LocalVariableTargetNode)
        raise Unsupported, "expected a local rescue variable"
      end
      raise Unsupported, "empty rescue clause" unless clause.statements
      yield clause, names, ref&.name
    end
  end
end
