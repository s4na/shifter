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
    { rescue: @rescue, target: @route.fetch("target"), steps: @sequence&.steps || [], issues: @issues.uniq }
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

  # A declaration names exceptions, not their Go equivalents. Preserve every
  # name for explicit binding. No exception classes are loaded or resolved.
  def error_mapping(node)
    block = node.block
    unless !node.receiver && block.is_a?(Prism::BlockNode) && !block.parameters && node.arguments
      raise Unsupported, "expected a fixed rescue block"
    end
    classes = node.arguments.arguments.map do |arg|
      unless (arg.is_a?(Prism::ConstantPathNode) || arg.is_a?(Prism::ConstantReadNode)) &&
          arg.slice.match?(/\A(?:::)?[A-Z]\w*(?:::[A-Z]\w*)*\z/)
        raise Unsupported, "expected named exceptions"
      end
      arg.slice
    end
    call = single(statements(block.body))
    options = pairs(single(arguments(call)), options: true)
    status = options["status"]
    unless classes.any? && classes.uniq == classes && call.name == :render && !call.receiver &&
        options.keys.sort == %w[json status] && status.is_a?(Prism::IntegerNode) && (400..599).cover?(status.value)
      raise Unsupported, "expected a fixed error response"
    end
    data = pairs(options["json"]).transform_values do |value|
      raise Unsupported, "dynamic error response" unless value.is_a?(Prism::StringNode)
      value.unescaped
    end
    unless data.any? && (data.keys + data.values).all? { |s| s.ascii_only? && s.match?(/\A[a-zA-Z0-9_ .:-]+\z/) }
      raise Unsupported, "unsupported error strings"
    end
    { classes:, status: status.value, body: JSON.generate(data) }
  end

  def inspect_body(owner, file, body)
    body.each do |node|
      next if node.is_a?(Prism::DefNode) && !node.receiver
      raise Unsupported, "unknown class effect" unless local_call?(node)
      case node.name.to_s
      when Sequence::MACRO
        @sequence.read(file, node)
      when "rescue_from"
        raise Unsupported, "multiple rescue declarations" if @rescue
        @rescue = error_mapping(node)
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
