# Read all declarations first. A later file may change the meaning of a
# call in an earlier action, even if the later class has no superclass.
class ControllerIndex
  include Syntax

  RESPONSES = %w[head render redirect_to].freeze

  def initialize(files)
    @declarations, @changed = {}, {}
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

  def lookup(key)
    file, node = declaration(key)
    unless node.is_a?(Prism::ClassNode) && node.superclass
      raise Unsupported, "expected a controller superclass"
    end
    names = {}
    methods, visible = inspect_ancestors(key, {}, names)
    [file, methods, visible, names]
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

  def changes(node, prefix)
    if node.is_a?(Prism::DefNode)
      @changed[prefix.delete_suffix("::")] = true if !node.receiver && RESPONSES.include?(node.name.to_s)
      return
    end
    path = case node
    when Prism::ClassNode, Prism::ModuleNode then node.constant_path
    when Prism::CallNode
      if !node.receiver && %i[attr attr_reader attr_accessor delegate].include?(node.name)
        args = node.arguments&.arguments.to_a
        literals = args.select { |arg| arg.is_a?(Prism::StringNode) || arg.is_a?(Prism::SymbolNode) }
        if literals.any? { |arg| RESPONSES.include?(arg.unescaped) }
          @changed[prefix.delete_suffix("::")] = true
        end
      end
      node.receiver if %i[class_eval module_eval class_exec module_exec define_method alias_method].include?(node.name)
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

  # Check all plausible local constant matches. External libraries and
  # application initialization still require review before using a reply.
  def inspect_ancestors(key, seen, names)
    return if seen[key]
    seen[key] = true
    _, node = declaration(key)
    body = statements(node.body)
    methods, visible = controller_methods(body)
    methods.each_key { |method| names[method] = true }
    dependencies = node.is_a?(Prism::ClassNode) && node.superclass ? [node.superclass] : []
    body.each do |item|
      next unless item.is_a?(Prism::CallNode) && !item.receiver
      if %i[include prepend].include?(item.name)
        dependencies.concat(arguments(item))
      elsif %i[attr attr_reader attr_accessor delegate].include?(item.name)
        item.arguments&.arguments.to_a.each do |arg|
          names[arg.unescaped] = true if arg.is_a?(Prism::StringNode) || arg.is_a?(Prism::SymbolNode)
        end
      end
    end
    dependencies.each do |dependency|
      path = dependency.slice
      next unless path.match?(/\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/)
      scope = path.start_with?("::") ? [] : key.split("::")
      loop do
        candidate = (scope + [path.delete_prefix("::")]).join("::")
        inspect_ancestors(candidate, seen, names) if @declarations.key?(candidate) || @changed[candidate]
        break if scope.empty?
        scope.pop
      end
    end
    [methods, visible]
  end
end
