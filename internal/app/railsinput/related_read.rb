# A guarded owner lookup and a collection read have two distinct outcomes
# when no children match. Retain the owner check even if a foreign key exists.
class RelatedRead
  include Syntax

  def initialize(classes, input, route)
    @classes, @input, @route = classes, input, route
  end

  def compile(assignment, value, projection)
    owner, key = lookup(assignment.value)
    calls = []
    while value.is_a?(Prism::CallNode)
      raise Unsupported, "expected a direct collection read" unless value.call_operator_loc&.slice == "."
      calls.unshift(value)
      value = value.receiver
    end
    link = calls.shift
    unless local?(value, assignment) && link && arguments(link).empty? &&
        calls.all? { |call| %i[order where limit offset all].include?(call.name) }
      raise Unsupported, "expected a collection on the checked parent"
    end
    association = association_for(owner, link.name.to_s)
    target = ActiveSupport::Inflector.classify(association.fetch("target_table"))
    relation = Relation.new(@classes, @input, @route)
    relation.collection(target, association, key, calls, projection).merge(parent_table: association.fetch("owner_table"))
  end

  private

  def lookup(node)
    unless node.is_a?(Prism::CallNode) && node.name == :find_by && node.receiver.is_a?(Prism::ConstantReadNode) &&
        node.call_operator_loc&.slice == "."
      raise Unsupported, "expected a parent primary key lookup"
    end
    owner = node.receiver.name.to_s
    query = pairs(single(arguments(node)))
    raise Unsupported, "expected a captured parent id" unless query.keys == ["id"] && query["id"].is_a?(Prism::CallNode)
    [owner, query["id"]]
  end

  def association_for(owner, name)
    links = Array(@input["associations"])
    link = single(links.select { |a| a["name"] == "#{owner}##{name}" })
    controller = ActiveSupport::Inflector.camelize(@route.fetch("target").split("#").first) + "Controller"
    table = link.fetch("owner_table")
    schema = single(@input.fetch("records").fetch("tables").select { |t| t["name"] == table })
    columns = schema.fetch("columns").map { |field| field.fetch("name") }
    file, scopes = @classes.model(owner, controller, reads: links, columns:)
    unless link["kind"] == "has_many" && link["owner_key"] == "id" && link["key_type"] == "integer" &&
        link["file"] == file && scopes.empty? && schema["key"] == "id" &&
        !columns.include?("type") &&
        table == ActiveSupport::Inflector.tableize(owner) && link["target_table"] == name &&
        link["target_key"] == ActiveSupport::Inflector.foreign_key(owner)
      raise Unsupported, "expected a plain has_many association"
    end
    link
  end
end
