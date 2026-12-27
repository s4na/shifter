# Read all declarations first. A later file may change the meaning of a
# call in an earlier action, even if the later class has no superclass.
class ControllerIndex
  include Syntax

  RESPONSES = %w[head render redirect_to respond_to].freeze
  DECLARATIONS = %i[
    public protected private before_action after_action around_action skip_before_action
    skip_after_action skip_around_action prepend_before_action prepend_after_action
    prepend_around_action append_before_action append_after_action append_around_action
    rescue_from layout protect_from_forgery skip_forgery_protection allow_browser
    rate_limit stale_when_importmap_changes helper_method wrap_parameters etag
  ].freeze
  MUTATIONS = %i[
    class_eval module_eval class_exec module_exec define_method alias_method
    remove_method undef_method send public_send __send__
  ].freeze

  def initialize(files)
    @declarations, @changed = {}, {}
    @defined = Hash.new { |h, key| h[key] = {} }
    files.each do |file, source|
      parsed = Prism.parse(source)
      abort "#{file}:#{parsed.errors.first.location.start_line}: syntax error" unless parsed.success?
      collect(file, parsed.value.statements, "")
    end
  end

  def each_controller
    @declarations.each do |key, entries|
      next unless key.end_with?("Controller")
      file, node = entries.find { |_, n| n.is_a?(Prism::ClassNode) }
      yield key, file, node if node
    end
  end

  # Yield each visible class and module for checks that also need
  # declarations outside method bodies, including mixin callbacks.
  def lookup(key, &check)
    file, node = declaration(key)
    unless node.is_a?(Prism::ClassNode) && node.superclass
      raise Unsupported, "expected a controller superclass"
    end
    review, names = [], {}
    methods, visible = inspect_ancestors(key, {}, review, names, &check)
    [file, methods, visible, review.first, names]
  end

  # Only a known chain to Base supplies the default template and flash
  # behavior. API-only and unresolved controllers require manual review.
  def base_controller?(controller)
    seen = {}
    key, _, klass = source(controller)
    while klass
      return false if seen[key] || !klass.is_a?(Prism::ClassNode) || !klass.superclass
      seen[key] = true
      key, _, klass = source(klass.superclass.slice, key)
    end
    key.delete_prefix("::") == "ActionController::Base"
  rescue Unsupported
    false
  end

  # Resolve a single static declaration. Reject multiple plausible
  # nesting scopes rather than choosing one by file or definition order.
  def source(reference, owner = "")
    raise Unsupported, "expected a static constant" unless reference.match?(/\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/)
    scope = reference.start_with?("::") ? [] : owner.split("::")
    candidates = []
    loop do
      key = (scope + [reference.delete_prefix("::")]).join("::")
      candidates << key if @declarations.key?(key) || @changed[key]
      break if scope.empty?
      scope.pop
    end
    if candidates.empty? && %w[ActionController::Base ActionController::API].include?(reference.delete_prefix("::"))
      return [reference, nil, nil]
    end
    raise Unsupported, "missing or ambiguous constant" unless candidates.one?
    key = candidates.first
    [key, *declaration(key)]
  end

  private

  def collect(file, body, prefix)
    return unless body
    return changes(body, prefix) unless body.is_a?(Prism::StatementsNode)
    body.body.each do |node|
      unless node.is_a?(Prism::ClassNode) || node.is_a?(Prism::ModuleNode)
        changes(node, prefix)
        next
      end
      path = node.constant_path.slice
      next unless path.match?(/\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/)
      key = path.start_with?("::") ? path.delete_prefix("::") : prefix + path
      (@declarations[key] ||= []) << [file, node]
      collect(file, node.body, key + "::")
    end
  end

  # Include definitions in callbacks such as an included block. A helper
  # can shadow a named route even when it is not itself an action.
  def remember_method(prefix, name, node)
    owner = prefix.delete_suffix("::")
    @changed[owner] = true if RESPONSES.include?(name)
    (@defined[owner][name] ||= []) << node
  end

  def changes(node, prefix)
    if node.is_a?(Prism::DefNode)
      remember_method(prefix, node.name.to_s, node) unless node.receiver
      return
    end
    path = case node
    when Prism::ClassNode, Prism::ModuleNode then node.constant_path
    when Prism::CallNode
      if local_call?(node) && %i[attr attr_reader attr_accessor delegate class_attribute].include?(node.name)
        args = node.arguments&.arguments.to_a
        literals = args.select { |arg| arg.is_a?(Prism::StringNode) || arg.is_a?(Prism::SymbolNode) }
        literals.each { |arg| remember_method(prefix, arg.unescaped, node) }
      elsif local_call?(node) && node.name.to_s.end_with?("=")
        remember_method(prefix, node.name.to_s, node)
      end
      if MUTATIONS.include?(node.name) && local_call?(node)
        @changed[prefix.delete_suffix("::")] = true
      elsif MUTATIONS.include?(node.name) || %i[include prepend set_callback skip_callback reset_callbacks].include?(node.name) ||
          node.name.to_s.end_with?("_action")
        node.receiver unless local_call?(node)
      end
    end
    if path
      name = path.slice.delete_prefix("::")
      @changed[name] = @changed[prefix + name] = true
    end
    node.compact_child_nodes.each { |child| changes(child, prefix) }
  end

  def declaration(key)
    entries = @declarations[key]
    raise Unsupported, "possible override of controller behavior" if @changed[key]
    unless entries&.one?
      raise Unsupported, "missing, reopened or ambiguous controller declaration"
    end
    entries.first
  end

  # Unknown macros can affect dispatch. Keep the first such location so
  # even a literal reply needs opt-in generation and a manual check.
  def inspect_body(file, body, dependencies, review)
    body.each do |item|
      next if item.is_a?(Prism::DefNode)
      if local_call?(item)
        next if DECLARATIONS.include?(item.name)
        if %i[include prepend].include?(item.name)
          dependencies.concat(arguments(item))
          next
        end
        if %i[included prepended].include?(item.name) && item.block.is_a?(Prism::BlockNode)
          inspect_body(file, statements(item.block.body), dependencies, review)
          next
        end
      end
      review << [file, item] if review.empty?
    end
  end

  # Check all plausible local constant matches. External libraries and
  # application initialization still require review before using a reply.
  def inspect_ancestors(key, seen, review, names, &check)
    return if seen[key]
    seen[key] = true
    file, node = declaration(key)
    check&.call(node)
    body = statements(node.body)
    methods, visible = controller_methods(body)
    names.merge!(@defined[key]) { |_, inherited, more| inherited + more }
    dependencies = node.is_a?(Prism::ClassNode) && node.superclass ? [node.superclass] : []
    inspect_body(file, body, dependencies, review)
    dependencies.each do |dependency|
      path = dependency.slice
      unless path.match?(/\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/)
        raise Unsupported, "expected a named parent or included module"
      end
      scope = path.start_with?("::") ? [] : key.split("::")
      loop do
        candidate = (scope + [path.delete_prefix("::")]).join("::")
        if @declarations.key?(candidate) || @changed[candidate]
          inspect_ancestors(candidate, seen, review, names, &check)
        end
        break if scope.empty?
        scope.pop
      end
    end
    [methods, visible]
  end
end
