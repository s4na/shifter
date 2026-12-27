require "pathname"

# Inspect likely overrides without loading application code.
class Health
  def initialize(evidence, files)
    @routes = evidence.fetch("routes")
    @sources = files.merge(evidence["sources"] || {})
    @issue = if !evidence.fetch("locked")
      "unverified Rails health version in Gemfile.lock"
    elsif @sources.any? { |file, source| custom?(file, source) }
      "possible Rails health override or custom format or time zone"
    end
  end

  def match?(index)
    @routes.key?(index.to_s)
  end

  def endpoint(index, route)
    issue = @routes.fetch(index.to_s)
    raise Unsupported, issue unless issue.empty?
    raise Unsupported, @issue if @issue
    { route:, kind: "rails_health", status: 200 }
  end

  private

  def custom?(file, source)
    return true if file == "app/controllers/rails/health_controller.rb"
    parsed = Prism.parse(source)
    !parsed.success? || override?(parsed.value, file)
  end

  def override?(node, file)
    case node
    when Prism::ClassNode, Prism::ModuleNode
      return true if %w[ActionController ActionController::Base].include?(node.constant_path.slice.delete_prefix("::"))
    when Prism::ConstantPathNode
      # The Prism version bundled with Ruby 3.3 has no ConstantPathNode#name.
      return true if node.slice.match?(/\bHealthController\b/)
    when Prism::ConstantReadNode, Prism::ConstantWriteNode
      return true if node.name == :HealthController
    when Prism::StringNode, Prism::SymbolNode
      return true if node.unescaped.b.match?(/\bHealthController\b/n)
    when Prism::CallNode, Prism::CallTargetNode, Prism::CallOrWriteNode,
         Prism::CallAndWriteNode, Prism::CallOperatorWriteNode
      receiver = node.receiver&.slice.to_s.delete_prefix("::")
      name = node.respond_to?(:write_name) ? node.write_name : node.name
      return true if %i[time_zone= ignore_accept_header= strict_accept_header=].include?(name)
      return true if receiver == "Time" && %i[zone= zone_default=].include?(name)
      return true if receiver == "ActionController::Base"
      return true if receiver == "Mime::Type" && !%i[lookup lookup_by_extension].include?(name)
      return true if %i[const_set remove_const autoload].include?(name) && %w[Rails ActionController].include?(receiver)
      if name == :on_load && node.arguments&.slice.to_s.match?(/\baction_controller(?:_base)?\b/)
        return true unless node.block.is_a?(Prism::BlockNode)
        body = node.block.body
        return true unless body.is_a?(Prism::StatementsNode) && body.body.all? { |item| checked_import?(item, file) }
      end
    end
    node.compact_child_nodes.any? { |child| override?(child, file) }
  end

  # Permit only literal relative imports that the same scan already covers.
  def checked_import?(call, file)
    return false unless call.is_a?(Prism::CallNode) && !call.receiver && call.name == :require_relative && !call.block
    args = call.arguments&.arguments
    return false unless args&.one? && args.first.is_a?(Prism::StringNode)
    target = args.first.unescaped
    return false if target.include?("\0")
    path = Pathname(file).dirname.join(target).cleanpath.to_s
    @sources.key?(path.delete_suffix(".rb") + ".rb")
  end
end
