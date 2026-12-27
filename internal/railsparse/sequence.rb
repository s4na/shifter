# Match the registrations first. Re-registering a symbolic filter
# replaces its earlier entry even when the new :only does not match.
class Sequence
  include Syntax
  MACRO = /\A(?:(prepend|append|skip)_)?(before|after|around)_action\z/

  def initialize(action)
    @action = action
    @entries = []
  end

  def read(file, node)
    operation, kind = MACRO.match(node.name.to_s).captures
    args = arguments(node).dup
    options = args.last.is_a?(Prism::KeywordHashNode) ? pairs(args.pop, options: true) : {}
    raise Unsupported, "expected callback symbols" if args.empty?
    allowed = operation == "skip" ? %w[only except raise] : %w[only except if unless]
    raise Unsupported, "dynamic callback options" unless (options.keys - allowed).empty?
    if options.key?("raise") && !options["raise"].is_a?(Prism::FalseNode)
      raise Unsupported, "unsupported skip options"
    end
    # Rails merges both conditions into the original filter separately.
    if operation == "skip" && options.key?("only") && options.key?("except")
      raise Unsupported, "combined skip filters"
    end
    active = applies?(options)
    guards = %w[if unless].filter_map do |condition|
      { condition:, method: symbol(options[condition]) } if options[condition]
    end
    methods = args.map { |arg| symbol(arg) }
    methods.each do |method|
      match = @entries.find { |entry| entry[:kind] == kind && entry[:method] == method }
      if operation == "skip"
        raise Unsupported, "skip without known callback" unless match || options.key?("raise")
        # Conditional skips add conditions to the registration. A later
        # skip still sees it, including on actions that no longer run it.
        if options.key?("only") || options.key?("except")
          match[:active] = false if match && active
        else
          @entries.delete(match)
        end
      else
        @entries.delete(match)
        entry = { kind:, method:, file:, line: node.location.start_line, guards:, active: }
        operation == "prepend" ? @entries.unshift(entry) : @entries.push(entry)
      end
    end
  end

  def steps
    @entries.filter_map { |entry| entry.except(:active) if entry[:active] }
  end

  private

  def applies?(options)
    match = true
    %w[only except].each do |key|
      next unless (value = options[key])
      actions = value.is_a?(Prism::ArrayNode) ? value.elements : [value]
      names = actions.map { |item| name(item) }
      raise Unsupported, "empty action filter" if names.empty?
      match = false if names.include?(@action) != (key == "only")
    end
    match
  end

  def symbol(node)
    unless node.is_a?(Prism::SymbolNode) && node.unescaped.match?(/\A[a-z_]\w*[!?]?\z/)
      raise Unsupported, "expected a named callback or condition"
    end
    node.unescaped
  end
end
