class Declarations
  include Syntax

  def initialize(files)
    @classes = Hash.new { |h, key| h[key] = [] }
    @modules = {}
    @dynamic = {}
    @reopened = {}
    files.each do |file, source|
      parsed = Prism.parse(source)
      abort "#{file}:#{parsed.errors.first.location.start_line}: syntax error" unless parsed.success?
      index(file, parsed.value.statements, "")
    end
  end

  # A top-level effect or a dynamic class declaration can install actions,
  # callbacks or a second definition that is invisible in a method body.
  def index(file, body, prefix)
    statements(body).each do |node|
      case node
      when Prism::ClassNode, Prism::ModuleNode
        path = node.constant_path.slice
        qualified = path.start_with?("::") ? path.delete_prefix("::") : prefix + path
        if node.is_a?(Prism::ModuleNode)
          @modules[qualified] = true
          index(file, node.body, qualified + "::")
        else
          @classes[qualified] << [file, node]
          # A class body runs immediately and can reopen a different class
          # or install callbacks there. Method bodies are not initializers.
          statements(node.body).each do |decl|
            mark_constants(decl, qualified + "::") unless decl.is_a?(Prism::DefNode)
          end
        end
      else
        @dynamic[file] = true
        mark_constants(node, prefix)
      end
    end
  rescue Unsupported
    @dynamic[file] = true
    mark_constants(body, prefix)
  end

  # An initializer in another source file can reopen an existing class,
  # including via a conditional declaration or an explicit receiver.
  def mark_constants(node, prefix)
    case node
    when Prism::ConstantReadNode, Prism::ConstantPathNode
      path = node.slice.delete_prefix("::")
      @reopened[path] = @reopened[prefix + path] = true
    when Prism::ConstantWriteNode
      @reopened[prefix + node.name.to_s] = true
    end
    node.compact_child_nodes.each { |child| mark_constants(child, prefix) }
  end

  def fetch(key)
    declarations = @classes[key]
    raise Unsupported, "missing or ambiguous class declaration" unless declarations.one? && !@reopened[key]
    file, node = declarations.first
    raise Unsupported, "dynamic file context" if @dynamic[file]
    [file, node]
  end

  def controller(path, action, writing:)
    qualified = ActiveSupport::Inflector.camelize(path) + "Controller"
    file, klass = fetch(qualified)
    parent = klass.superclass&.slice
    if parent == "ApplicationController"
      unshadowed(qualified, parent)
      _, base = fetch("ApplicationController")
      raise Unsupported, "untranslated controller inheritance" unless statements(base.body).empty?
      parent = base.superclass&.slice
    end
    unless %w[ActionController::API ActionController::Base].include?(parent)
      raise Unsupported, "untranslated controller inheritance"
    end
    framework = parent == "ActionController::API" ? ActionController::API : ActionController::Base
    if writing
      raise Unsupported, "expected API controller without browser callbacks" unless parent == "ActionController::API"
      unshadowed(qualified, parent)
      [parent, "ActiveRecord::Base"].each do |base|
        raise Unsupported, "overridden framework class" if @classes.key?(base) || @reopened.key?(base)
      end
    end
    loader = RecordLoader.new(file, action)
    methods, helpers = {}, {}
    visible = methods
    statements(klass.body).each do |decl|
      if local_call?(decl) && decl.name == :before_action
        loader.register(decl)
        next
      end
      destination = visible
      if decl.is_a?(Prism::CallNode) && !decl.receiver && decl.name == :private
        args = arguments(decl)
        if args.empty?
          visible = helpers
          next
        end
        # A "private def" affects only the method passed to private.
        decl = single(args)
        destination = helpers
      end
      unless decl.is_a?(Prism::DefNode) && !decl.receiver &&
          !framework.method_defined?(decl.name) && !framework.private_method_defined?(decl.name) &&
          !methods.key?(decl.name) && !helpers.key?(decl.name)
        raise Unsupported, "controller callback, framework override or dynamic declaration"
      end
      destination[decl.name] = decl
    end
    selected = methods.fetch(action.to_sym) { raise Unsupported, "missing public action" }
    raise Unsupported, "action with parameters" if selected.parameters
    [file, selected, helpers, framework, loader.resolve(methods, helpers, writing:)]
  end

  # The rescue clause must resolve to Rails' own exception. A nested
  # namespace can hide ActiveRecord even without redefining the exception.
  def record_not_found!(controller)
    %w[ActiveRecord ActiveRecord::RecordNotFound ActiveRecord::Base].each do |key|
      unshadowed(controller, key)
      unshadowed("ApplicationController", key)
      raise Unsupported, "overridden Active Record namespace" if declared?(key)
    end
  end

  def declared?(key)
    @classes.key?(key) || @reopened.key?(key) || @modules.key?(key)
  end

  def unshadowed(controller, key)
    nesting = controller.split("::")
    until nesting.empty?
      name = (nesting + [key]).join("::")
      raise Unsupported, "ambiguous constant lookup" if declared?(name)
      nesting.pop
    end
  end

  def model(key, controller, reads: [], columns: [])
    unshadowed(controller, key)
    file, klass = fetch(key)
    case klass.superclass&.slice
    when "ApplicationRecord"
      _, base = fetch("ApplicationRecord")
      abstract = single(statements(base.body))
      unless base.superclass&.slice == "ActiveRecord::Base" &&
          (abstract.slice == "primary_abstract_class" || abstract.slice.match?(/\Aself\.abstract_class\s*=\s*true\z/))
        raise Unsupported, "untranslated model inheritance"
      end
    when "ActiveRecord::Base"
    else raise Unsupported, "untranslated model inheritance"
    end
    # Even a read can run callbacks or use custom JSON serialization.
    scopes, required = {}, []
    statements(klass.body).each do |decl|
      args = arguments(decl)
      if decl.name == :validates && !decl.receiver
        required.concat(presence_fields(args, columns))
        next
      end
      if %i[has_many belongs_to].include?(decl.name) && !decl.receiver && args.one? && args.first.is_a?(Prism::SymbolNode)
        label = name(args.first)
        if columns.include?(label) || %w[attributes as_json serializable_hash read_attribute to_json].include?(label)
          raise Unsupported, "association shadows a record field or serializer"
        end
        association = "#{key}##{label}"
        next if reads.any? { |a| a["name"] == association && a["file"] == file &&
          a["kind"] == decl.name.to_s && a["line"] == decl.location.start_line && Array(a["omitted"]).empty? }
      end
      unless decl.name == :scope && !decl.receiver && args.length == 2 &&
          args.first.is_a?(Prism::SymbolNode) && args.last.is_a?(Prism::LambdaNode)
        raise Unsupported, "model callback, custom mapping or dynamic declaration"
      end
      scope_name = args.first.unescaped
      raise Unsupported, "ambiguous scope" if scopes.key?(scope_name)
      scopes[scope_name] = decl
    end
    raise Unsupported, "duplicate presence validation" unless required.uniq == required
    verify_presence_validator(key, klass.superclass.slice) if required.any?
    [file, scopes, required]
  end

  private

  # Rails resolves the validator constant on the model. A class in a
  # second file can replace the built-in validator without reopening the model.
  def verify_presence_validator(model, parent)
    owners = [model, parent, "ActiveRecord::Base", "ActiveRecord::Validations", "ActiveModel::Validations"]
    owners.each do |owner|
      key = "#{owner}::PresenceValidator"
      if @classes.key?(key) || @reopened.key?(key)
        raise Unsupported, "overridden presence validator"
      end
    end
  end

  # Only explicit presence declarations. Conditions, custom messages and
  # extra validators can change when a write fails or what errors it returns.
  def presence_fields(args, columns)
    options = args.last
    unless args.size >= 2 && options.is_a?(Prism::KeywordHashNode)
      raise Unsupported, "expected literal presence validation"
    end
    rules = pairs(options, options: true)
    unless rules.keys == ["presence"] && rules["presence"].is_a?(Prism::TrueNode)
      raise Unsupported, "unsupported validation options"
    end
    args[0...-1].map do |key|
      unless key.is_a?(Prism::SymbolNode) && columns.include?(key.unescaped)
        raise Unsupported, "expected validation on a known column"
      end
      key.unescaped
    end
  end
end
