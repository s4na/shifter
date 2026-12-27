# A candidate is valid only for JSON requests and only after explicit
# approval of the action, negotiated variant and supplied data.
class ViewSites
  include Syntax

  # API-only controllers can answer 204 even when a template exists.
  # Require a resolvable chain to ActionController::Base.
  def self.for_controller(names, path, action, index, controller)
    return new({}, path, action) if names.empty?
    seen = {}
    key, _, klass = index.source(controller)
    while klass
      return new({}, path, action) if seen[key] || !klass.is_a?(Prism::ClassNode) || !klass.superclass
      seen[key] = true
      key, _, klass = index.source(klass.superclass.slice, key)
    end
    new(key.delete_prefix("::") == "ActionController::Base" ? names : {}, path, action)
  rescue Unsupported
    new({}, path, action)
  end

  def initialize(names, path, action)
    @names, @path, @action = names, path, action
  end

  def implicit
    match(@action, 200, true)
  end

  def explicit(node)
    return unless local_call?(node) && node.name == :render && !node.block
    args = arguments(node).dup
    options = args.last.is_a?(Prism::KeywordHashNode) ? pairs(args.pop, options: true) : {}
    return unless (options.keys - %w[status]).empty? && args.length <= 1
    target = args.empty? ? @action : name(args.first)
    match(target, status(options["status"]), false)
  rescue Unsupported
    nil
  end

  private

  def match(target, code, implicit)
    return if [204, 205, 304].include?(code)
    return unless target.match?(%r{\A(?:[a-zA-Z0-9_]+/)*[a-zA-Z0-9][a-zA-Z0-9_]*\z})
    full = target.include?("/") ? target : "#{@path}/#{target}"
    name = "#{full}.json.jbuilder"
    { name:, status: code, implicit: } if @names.key?(name)
  end
end
