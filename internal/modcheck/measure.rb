# Resolve simple constants within a directory. Never load the input.
require "json"
require "prism"

class Script
  def initialize(file, text, peers)
    @peers = peers
    parsed = Prism.parse(text)
    abort "invalid Ruby source in #{file}" unless parsed.success?
    @file = file
    @tree = parsed.value
    @classes = {}
    collect(@tree)
  end

  def collect(node)
    if node.is_a?(Prism::ClassNode) || node.is_a?(Prism::ModuleNode)
      name = node.constant_path.slice
      @classes[name] = node
      @peers[name] = "#{@file}:#{name}"
    end
    node.compact_child_nodes.each { |child| collect(child) }
  end

  def walk(node, &block)
    return if node.is_a?(Prism::ClassNode) || node.is_a?(Prism::ModuleNode)
    yield node
    node.compact_child_nodes.each { |child| walk(child, &block) }
  end

  def units
    [unit("<top>", @tree, @tree)] + @classes.map { |name, node| unit(name, node.body, node) }
  end

  def span(node)
    node.location.end_line - node.location.start_line + 1
  end

  def unit(name, body, node)
    methods, imports, edges, variables = {}, [], [], {}
    roots = [body]
    roots << node.superclass if node.is_a?(Prism::ClassNode)
    roots.compact.each do |root|
      walk(root) do |part|
        case part
        when Prism::DefNode
          key = part.receiver ? :"self.#{part.name}" : part.name
          methods[key] = part
        when Prism::ConstantReadNode
          imports << @peers[part.slice] if @peers.key?(part.slice) && name != part.slice
        end
      end
    end

    methods.each do |key, method|
      walk(method) do |part|
        case part
        when Prism::CallNode
          if (!part.receiver || part.receiver.is_a?(Prism::SelfNode)) && methods.key?(part.name)
            edges << [key, part.name]
          end
        when Prism::InstanceVariableReadNode, Prism::InstanceVariableWriteNode
          # Sharing an instance variable also connects two methods.
          variables[part.name] ||= key
          edges << [key, variables[part.name]]
        end
      end
    end
    { file: @file, name:, lines: span(node), imports: imports.uniq,
      methods: methods.transform_values { |method| span(method) }, edges: edges.uniq }
  end
end

peers = Hash.new { |h, dir| h[dir] = {} }
scripts = JSON.parse(STDIN.read).map { |file, text| Script.new(file, text, peers[File.dirname(file)]) }
puts JSON.generate(scripts.flat_map(&:units))
