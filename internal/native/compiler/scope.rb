# A route compilation can coexist with unrelated jobs, mailers and channels.
# Identify them by ancestry, never by filename. Keep their names in the
# lexical index so a reference cannot silently bind to a different constant.
module APIScope
  FRAMEWORK = %w[ActiveJob::Base ActionMailer::Base ActionCable::Channel::Base ActionCable::Connection::Base].freeze
  EXCEPTIONS = %w[Exception FrozenError IOError IndexError NameError RangeError RegexpError SocketError SystemCallError
                  SystemStackError TypeError ZeroDivisionError JSON::JSONError JSON::GeneratorError JSON::NestingError
                  JSON::ParserError Timeout::Error Net::HTTPBadResponse ActiveRecord::ActiveRecordError
                  ActiveRecord::RecordNotFound ActionController::ParameterMissing ActiveModel::ForbiddenAttributesError
                  ActionDispatch::Http::Parameters::ParseError Mysql2::Error Redis::BaseError].freeze
  RESERVED = %w[BasicObject Object Class Kernel File Dir IO Process Enumerable Time URI Rails ActiveSupport
                ActionController ActiveRecord ActiveJob ActionMailer ActionCable].freeze

  private

  # Multiple files can wrap different definitions in the same namespace.
  # Reopening classes or modules with state, calls or methods is still unsafe.
  def namespace?(node)
    node.is_a?(Prism::ModuleNode) && statements(node.body).all? do |member|
      member.is_a?(Prism::ClassNode) || member.is_a?(Prism::ModuleNode)
    end
  end

  def isolate_framework
    reserved = RESERVED + (self.class::BUILTINS + EXCEPTIONS).map { |path| path.split("::").first }
    @types.each do |owner, node|
      reject(node, "reserved namespace") if reserved.include?(owner.split("::").first)
      base = lineage(owner).last
      next unless FRAMEWORK.include?(base)
      statements(node.body).each { |member| framework_member(base, member) }
      @omitted[owner] = true
    end
    @types.each do |owner, node|
      check_boundary(node, owner.rpartition("::").first)
    end
    @methods.delete_if { |(owner, _, _), _| @omitted.key?(owner) }
  end

  def check_boundary(node, path)
    reject(node, "abstract record outside inheritance") if @abstract.key?(path)
    return if @omitted.empty?
    until path.empty?
      reject(node, "reference outside the API") if @omitted.key?(path)
      path = path.rpartition("::").first
    end
  end

  # An ordinary instance method only runs if invoked. Class-load expressions,
  # singleton hooks, callback blocks and arbitrary DSLs are not inert.
  def framework_member(base, node)
    return if node.is_a?(Prism::DefNode) && !node.receiver
    if node.is_a?(Prism::CallNode) && !node.receiver && !node.block
      args = node.arguments&.arguments.to_a
      return if %i[private protected public].include?(node.name) && args.empty?
      case [base, node.name]
      when ["ActiveJob::Base", :queue_as]
        return if args.one? && args.first.is_a?(Prism::SymbolNode)
      when ["ActionMailer::Base", :layout]
        return if args.one? && args.first.is_a?(Prism::StringNode)
      when ["ActionMailer::Base", :default]
        return if args.one? && option_keys(args.first) == ["from"] &&
          args.first.elements.first.value.is_a?(Prism::StringNode)
      when ["ActionCable::Connection::Base", :identified_by]
        return if args.one? && args.first.is_a?(Prism::SymbolNode)
      end
    end
    reject(node, "unsupported framework declaration")
  end
end
