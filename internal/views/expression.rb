# frozen_string_literal: true

require "prism"
require "json"

class Unsupported < StandardError; end

# Only data paths and JSON literals can supply values. Never inspect a
# Ruby object by invoking a method named by an input template.
module Expression
  def require_shape(condition, message = "unsupported Jbuilder expression")
    raise Unsupported, message unless condition
  end

  def key(value)
    name = value.to_s
    require_shape(name.match?(/\A[a-zA-Z_]\w*\z/), "expected a static key")
    name
  end

  def symbol(node)
    require_shape(node.is_a?(Prism::SymbolNode))
    key(node.unescaped)
  end

  def path(node)
    case node
    when Prism::InstanceVariableReadNode, Prism::LocalVariableReadNode, Prism::ConstantReadNode
      [node.name.to_s]
    when Prism::CallNode
      require_shape(!node.arguments && !node.block && !node.opening_loc)
      require_shape(node.name.to_s.match?(/\A[a-z_]\w*\??\z/))
      return [node.name.to_s] unless node.receiver
      require_shape(node.receiver && node.call_operator_loc&.slice == ".")
      path(node.receiver) + [node.name.to_s]
    else
      raise Unsupported, "expected a simple data path"
    end
  end

  def lookup(node)
    steps = path(node)
    require_shape(steps.first != "json", "builder used as a data source")
    steps
  end

  def options(node)
    require_shape(node.is_a?(Prism::KeywordHashNode))
    node.elements.each_with_object({}) do |entry, result|
      require_shape(entry.is_a?(Prism::AssocNode))
      name = symbol(entry.key)
      require_shape(!result.key?(name))
      result[name] = entry.value
    end
  end

  def partial_name(node)
    require_shape(node.is_a?(Prism::StringNode))
    name = node.unescaped
    require_shape(name.match?(%r{\A(?:[a-zA-Z0-9_-]+/)+[a-zA-Z0-9_-]+\z}), "expected a view-root partial path")
    dir, _, base = name.rpartition("/")
    "#{dir}/_#{base}.json.jbuilder"
  end

  def parameters(block)
    require_shape(block.is_a?(Prism::BlockNode))
    return [] unless block.parameters
    require_shape(block.parameters.is_a?(Prism::BlockParametersNode) && block.parameters.locals.empty?)
    params = block.parameters.parameters
    return [] unless params
    require_shape(params.compact_child_nodes == params.requireds)
    params.requireds.map do |param|
      require_shape(param.is_a?(Prism::RequiredParameterNode))
      key(param.name)
    end
  end
end
