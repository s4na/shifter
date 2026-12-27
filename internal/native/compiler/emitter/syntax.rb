# frozen_string_literal: true

require "json"
require "prism"

class Unsupported < StandardError
  attr_reader :node, :reason

  def initialize(node, reason)
    @node, @reason = node, reason
    super("line #{node&.location&.start_line || 1}: #{reason}")
  end
end

module Syntax
  def reject(node, reason)
    raise Unsupported.new(node, reason)
  end

  def statements(node)
    return [] unless node
    reject(node, "expected statements") unless node.is_a?(Prism::StatementsNode)
    node.body
  end

  def one(nodes, owner)
    reject(owner, "expected one expression") unless nodes.one?
    nodes.first
  end

  def constant_name(node)
    unless (node.is_a?(Prism::ConstantReadNode) || node.is_a?(Prism::ConstantPathNode)) &&
        node.slice.match?(/\A[A-Z]\w*(?:::[A-Z]\w*)*\z/)
      reject(node, "expected a static constant path")
    end
    node.slice
  end

  def name(node)
    unless (node.is_a?(Prism::StringNode) || node.is_a?(Prism::SymbolNode)) &&
        node.unescaped.ascii_only? && node.unescaped.match?(/\A[a-zA-Z_]\w*[?!]?\z/)
      reject(node, "expected a literal name")
    end
    node.unescaped
  end

  # Only printable ASCII reaches the output verbatim. Every other byte
  # (including double quotes and backslashes) gets a fixed-width Go escape.
  def quote(text)
    value = text.to_s
    reject(nil, "invalid UTF-8 literal") unless value.ascii_only? ||
      (value.encoding == Encoding::UTF_8 && value.valid_encoding?)
    '"' + value.b.gsub(/[^ -!#-\[\]-~]/n) { |byte| "\\x%02x" % byte.ord } + '"'
  end

  def names(values)
    "[]string{#{values.map { |value| quote(value) }.join(",")}}"
  end

  def alternative(node)
    return node.subsequent if node.respond_to?(:subsequent)
    node.respond_to?(:else_clause) ? node.else_clause : node.consequent
  end
end
