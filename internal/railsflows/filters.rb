# Connect calls to filters from the same source snapshot. Two calls can
# share a line, a helper name or even a byte column in different files.
class FilterSites
  include Syntax

  def initialize(filters, file, action, methods, definitions)
    @helpers, @inline = {}, {}
    return if definitions.key?("params")

    positions = filters.select { |f| f["file"] == file }.group_by { |f| f.values_at("line", "column") }
    positions.each do |position, entries|
      next unless entries.one? && position.last
      filter = entries.first
      name = filter.fetch("method")
      @inline[position] = filter["name"] if name == action

      # Do not guess which module's implementation Ruby will call.
      method = methods[name]
      next unless method && definitions.fetch(name, []).one? && !method.parameters
      next unless method.body.is_a?(Prism::StatementsNode) && method.body.body.one?
      call = method.body.body.first
      next unless direct?(call) && at(call) == position
      @helpers[name] = filter["name"]
    end
  end

  def match(node)
    return @inline[at(node)] if direct?(node) && !local_call?(node)
    @helpers[node.name.to_s] if local_call?(node) && !node.arguments && !node.block
  end

  private

  def direct?(call)
    call.is_a?(Prism::CallNode) && %i[permit expect].include?(call.name)
  end

  def at(node)
    [node.location.start_line, node.location.start_column + 1]
  end
end
