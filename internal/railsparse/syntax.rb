# frozen_string_literal: true

require "json"
require "prism"
require "action_controller"
require "active_support/inflector"

class Unsupported < StandardError; end

# Only inspect the AST. Class names and call expressions must never be
# resolved against the application's Ruby environment.
module Syntax
  def statements(body)
    return [] unless body
    raise Unsupported, "unsupported control flow" unless body.is_a?(Prism::StatementsNode)
    body.body
  end

  def single(nodes)
    raise Unsupported, "expected one expression" unless nodes.one?
    nodes.first
  end

  def arguments(call)
    raise Unsupported, "expected a direct call" unless call.is_a?(Prism::CallNode) && !call.block
    call.arguments&.arguments.to_a
  end

  def local_call?(node)
    node.is_a?(Prism::CallNode) && (!node.receiver || node.receiver.is_a?(Prism::SelfNode))
  end

  def name(node)
    raise Unsupported, "expected a literal name" unless node.is_a?(Prism::SymbolNode) || node.is_a?(Prism::StringNode)
    node.unescaped
  end

  # A bare visibility keyword changes the default for future definitions.
  # Arguments change only the named methods, including an inline def.
  def controller_methods(nodes)
    definitions, visible, default = {}, {}, true
    nodes.each do |node|
      if node.is_a?(Prism::AliasMethodNode) || node.is_a?(Prism::UndefNode)
        raise Unsupported, "controller aliases or removes methods"
      elsif node.is_a?(Prism::DefNode) && !node.receiver
        visible[register_method(definitions, node)] = default
      elsif local_call?(node)
        case node.name
        when :private, :protected, :public
          args = arguments(node)
          default = node.name == :public if args.empty?
          args = args.first.elements if args.one? && args.first.is_a?(Prism::ArrayNode)
          args.each do |arg|
            key = arg.is_a?(Prism::DefNode) ? register_method(definitions, arg) : name(arg)
            visible[key] = node.name == :public
          end
        when :define_method, :alias_method, :remove_method, :undef_method
          raise Unsupported, "dynamic controller methods"
        end
      end
    end
    [definitions, visible]
  end

  def register_method(definitions, node)
    key = node.name.to_s
    raise Unsupported, "ambiguous controller method" if node.receiver || definitions.key?(key)
    definitions[key] = node
    key
  end

  def pairs(node, options: false)
    unless node.is_a?(Prism::HashNode) || node.is_a?(Prism::KeywordHashNode)
      raise Unsupported, "expected a literal hash"
    end
    node.elements.each_with_object({}) do |entry, hash|
      unless entry.is_a?(Prism::AssocNode) && (!options || entry.key.is_a?(Prism::SymbolNode))
        raise Unsupported, "dynamic options"
      end
      key = name(entry.key)
      raise Unsupported, "duplicate key" if hash.key?(key)
      hash[key] = entry.value
    end
  end

  def local?(node, assignment)
    read = assignment.is_a?(Prism::LocalVariableWriteNode) ? Prism::LocalVariableReadNode : Prism::InstanceVariableReadNode
    node.is_a?(read) && node.name == assignment.name
  end

  def status(node)
    return 200 unless node
    code = case node
    when Prism::IntegerNode then node.value
    when Prism::SymbolNode then Rack::Utils.status_code(node.unescaped.to_sym)
    end
    raise Unsupported, "unsupported HTTP status" unless code && (200..599).cover?(code)
    code
  rescue ArgumentError
    raise Unsupported, "unsupported HTTP status"
  end

  def literal(node)
    case node
    when Prism::StringNode, Prism::SymbolNode then node.unescaped
    when Prism::TrueNode then true
    when Prism::FalseNode then false
    when Prism::NilNode then nil
    when Prism::IntegerNode
      raise Unsupported, "out of range integer" unless (-(2**63)...2**63).cover?(node.value)
      node.value
    when Prism::FloatNode
      raise Unsupported, "nonfinite number" unless node.value.finite?
      node.value
    when Prism::ArrayNode then node.elements.map { |item| literal(item) }
    when Prism::HashNode then pairs(node).transform_values { |item| literal(item) }
    else raise Unsupported, "dynamic response value"
    end
  end
end
