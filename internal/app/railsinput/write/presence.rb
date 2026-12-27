# A validation branch must account for the exact object being saved, both
# responses and the complete sequence of statements. Reuse RecordWrite's
# assignment, lookup and filter checks after checking the two branches.
module PresenceBranches
  private

  def checked_write(nodes)
    assigned, branch = nodes
    unless nodes.size == 2 && %w[POST PUT PATCH].include?(@verb) &&
        (assigned.is_a?(Prism::LocalVariableWriteNode) || assigned.is_a?(Prism::InstanceVariableWriteNode))
      raise Unsupported, "expected one record assignment before validation"
    end
    failure = branch.respond_to?(:subsequent) ? branch.subsequent : branch.consequent
    raise Unsupported, "expected explicit validation failure" unless failure.is_a?(Prism::ElseNode)
    code, record = response(single(statements(branch.statements)))
    create = @verb == "POST"
    unless code == (create ? 201 : 200) && local?(record, assigned)
      raise Unsupported, "expected the saved record"
    end
    validation_errors(single(statements(failure.statements)), assigned)
    call = branch.predicate
    args = arguments(call)
    unless call.call_operator_loc&.slice == "." && local?(call.receiver, assigned) &&
        (create ? call.name == :save && args.empty? : call.name == :update && args.one?)
      raise Unsupported, "expected direct save or update"
    end
    [code, record, create ? [assigned] : [assigned, call]]
  end

  def validation_errors(call, assigned)
    options = pairs(single(arguments(call)), options: true)
    value = options.delete("json")
    unless !call.receiver && call.name == :render && options.keys == ["status"] &&
        status(options["status"]) == 422 && arguments(value).empty? && value.name == :errors &&
        value.call_operator_loc&.slice == "." && local?(value.receiver, assigned)
      raise Unsupported, "expected the same record's errors with status 422"
    end
  end
end
