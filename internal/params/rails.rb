# frozen_string_literal: true

require "json"
require "prism"

class Unsupported < StandardError; end

class Filters
  def initialize
    @filters, @issues, @names = [], [], {}
  end

  def read(files)
    files.each do |file, text|
      tree = Prism.parse(text)
      abort "#{file}:#{tree.errors.first.location.start_line}: syntax error" unless tree.success?
      @file = file
      visit(tree.value, nil, nil)
    end
    { filters: @filters, issues: @issues }
  end

  private

  def visit(node, method, parent)
    method = node.name.to_s if node.is_a?(Prism::DefNode)
    if node.is_a?(Prism::CallNode) && %i[expect expect! permit permit! require required].include?(node.name)
      # Report a require+permit chain as one filter, including on failure.
      chained = parent.is_a?(Prism::CallNode) && parent.receiver == node && %i[permit permit!].include?(parent.name)
      analyze(node, method, parent) if !chained && starts_with_params?(node)
    end
    node.compact_child_nodes.each { |child| visit(child, method, node) }
  end

  def starts_with_params?(node)
    while node.is_a?(Prism::CallNode)
      return true if node.name == :params && (!node.receiver || node.receiver.is_a?(Prism::SelfNode))
      node = node.receiver
    end
    node.is_a?(Prism::LocalVariableReadNode) && node.name == :params
  end

  def analyze(node, method, parent)
    location = { file: @file, line: node.location.start_line }
    raise Unsupported, "expected a controller method" unless method
    if parent.is_a?(Prism::CallNode) && parent.receiver == node
      raise Unsupported, "further processing of filtered parameters"
    end
    args = arguments(node)
    receiver = node.receiver
    mode = node.name.to_s
    if node.name == :permit && receiver.is_a?(Prism::CallNode) && %i[require required].include?(receiver.name)
      required = arguments(receiver)
      raise Unsupported, "expected one required root" unless required.size == 1
      root = key(required.first)
      receiver = receiver.receiver
      mode = "require_permit"
    elsif !%i[permit expect].include?(node.name)
      raise Unsupported, "expected permit or expect with an explicit field list"
    end
    unless receiver.is_a?(Prism::CallNode) && receiver.name == :params && arguments(receiver).empty? &&
        (!receiver.receiver || receiver.receiver.is_a?(Prism::SelfNode))
      raise Unsupported, "expected a direct params receiver"
    end
    list = fields(args)
    @filters << location.merge(column: node.location.start_column + 1,
                               name: unique_name(method), method:, mode:, root:, fields: list).compact
  rescue Unsupported => e
    @issues << location.merge(reason: e.message)
  end

  def unique_name(base)
    name, i = base, 1
    while @names.key?(name)
      i += 1
      name = "#{base}_#{i}"
    end
    @names[name] = true
    name
  end

  def arguments(call)
    raise Unsupported, "unexpected block or safe navigation" if call.block || call.call_operator_loc&.slice == "&."
    call.arguments&.arguments.to_a
  end

  def key(node)
    unless (node.is_a?(Prism::SymbolNode) || node.is_a?(Prism::StringNode)) &&
        node.unescaped.match?(/\A[a-zA-Z_][a-zA-Z0-9_-]*\z/)
      raise Unsupported, "expected a literal field name"
    end
    node.unescaped
  end

  def fields(nodes)
    list = nodes.flat_map do |node|
      case node
      when Prism::ArrayNode then fields(node.elements)
      when Prism::HashNode, Prism::KeywordHashNode
        raise Unsupported, "unrestricted hash" if node.elements.empty?
        node.elements.map do |entry|
          raise Unsupported, "dynamic field list" unless entry.is_a?(Prism::AssocNode)
          child(entry.value).merge(key: key(entry.key))
        end
      else [{ key: key(node), kind: "scalar" }]
      end
    end
    raise Unsupported, "empty field list" if list.empty?
    raise Unsupported, "duplicate field" unless list.uniq { |item| item[:key] }.size == list.size
    list
  end

  def child(node)
    if node.is_a?(Prism::ArrayNode)
      return { kind: "scalars" } if node.elements.empty?
      if node.elements.size == 1 && node.elements.first.is_a?(Prism::ArrayNode)
        return { kind: "objects", fields: fields(node.elements.first.elements) }
      end
    end
    { kind: "object", fields: fields([node]) }
  end
end

puts JSON.generate(Filters.new.read(JSON.parse(STDIN.read)))
