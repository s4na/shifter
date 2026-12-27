# Trace the order of declarations without loading an application. Unresolved
# class effects block execution, but retain the other registrations for review.
class Chain
  include Syntax

  def initialize(index, route, sources)
    @index, @route, @sources = index, route, sources
    @seen, @active, @issues = {}, {}, []
  end

  def read
    path, action = @route.fetch("target").split("#", 2)
    raise Unsupported, "expected a controller action" unless path && action
    @sequence = Sequence.new(action)
    visit(ActiveSupport::Inflector.camelize(path) + "Controller", "", false)
    result
  rescue Unsupported => error
    issue(@route.fetch("file"), @route.fetch("line"), error.message)
    result
  end

  private

  def result
    { target: @route.fetch("target"), steps: @sequence&.steps || [], issues: @issues.uniq }
  end

  def issue(file, line, reason)
    ref = { file:, line:, reason: }
    @issues << (@sources[ref] ||= @sources.length)
  end

  def visit(reference, owner, concern)
    key, file, node = @index.source(reference, owner)
    return if !node && !concern
    raise Unsupported, "cycle in callback sources" if @active[key]
    return if @seen[key]
    @seen[key] = @active[key] = true
    begin
      body = statements(node&.body)
      if concern
        read_concern(key, file, node, body)
      else
        read_class(key, file, node, body)
      end
    ensure
      @active.delete(key)
    end
  end

  def read_class(key, file, node, body)
    unless node.is_a?(Prism::ClassNode) && node.superclass
      raise Unsupported, "expected a named controller superclass"
    end
    begin
      visit(node.superclass.slice, key, false)
    rescue Unsupported => error
      issue(file, node.location.start_line, error.message)
    end
    inspect_body(key, file, body)
  end

  def read_concern(key, file, node, body)
    unless node.is_a?(Prism::ModuleNode) && body.first&.slice == "extend ActiveSupport::Concern"
      raise Unsupported, "unresolved included module"
    end
    blocks = []
    body.drop(1).each do |part|
      if local_call?(part) && part.name == :included && !part.arguments &&
          part.block.is_a?(Prism::BlockNode) && !part.block.parameters
        blocks << part.block
      elsif local_call?(part) && %i[include private protected public].include?(part.name)
        inspect_body(key, file, [part])
      elsif !part.is_a?(Prism::DefNode) || part.receiver
        issue(file, part.location.start_line, "unknown concern declaration")
      end
    end
    raise Unsupported, "multiple inclusion blocks" if blocks.size > 1
    blocks.each { |block| inspect_body(key, file, statements(block.body)) }
  end

  def inspect_body(owner, file, body)
    body.each do |node|
      next if node.is_a?(Prism::DefNode) && !node.receiver
      raise Unsupported, "unknown class effect" unless local_call?(node)
      case node.name.to_s
      when Sequence::MACRO
        @sequence.read(file, node)
      when "include"
        refs = arguments(node)
        raise Unsupported, "missing included module" if refs.empty?
        # Module#include appends the last argument first.
        refs.reverse_each do |ref|
          visit(ref.slice, owner, true)
        rescue Unsupported => error
          issue(file, node.location.start_line, error.message)
        end
      when "private", "protected", "public"
        arguments(node).each do |arg|
          next if arg.is_a?(Prism::DefNode) && !arg.receiver
          name(arg)
        end
      else
        raise Unsupported, "class declaration needs review"
      end
    rescue Unsupported => error
      issue(file, node.location.start_line, error.message)
    end
  end
end

files, routes = JSON.parse(STDIN.read)
index = ControllerIndex.new(files)
sources = {}
chains = Array(routes).uniq { |route| route.fetch("target") }.map { |route| Chain.new(index, route, sources).read }
puts JSON.generate(chains: chains, issues: sources.keys)
