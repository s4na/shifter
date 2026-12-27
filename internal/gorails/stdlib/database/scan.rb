# frozen_string_literal: true

class ShiftedProgram
  SQL_NULL = {
    "sql.NullBool" => ["Bool", "bool"], "sql.NullString" => ["String", "string"],
    "sql.NullInt64" => ["Int64", "int64"], "sql.NullInt32" => ["Int32", "int32"],
    "sql.NullInt16" => ["Int16", "int16"], "sql.NullByte" => ["Byte", "uint8"],
    "sql.NullFloat64" => ["Float64", "float64"]
  }.freeze

  def cursor_call(rows, name, args)
    return scan_columns(rows.current, args) if name == "Scan"
    raise Unsupported unless args.empty?
    case name
    when "Next" then advance_cursor(rows)
    when "Close" then close_cursor(rows)
    when "Err" then rows.error
    else raise Unsupported
    end
  end

  def advance_cursor(rows)
    return false if rows.closed
    if (failure = rows.context&.err || rows.db.transaction&.context&.err)
      rows.error = failure
      close_cursor(rows)
      return false
    end
    rows.current = rows.cursor.next
    true
  rescue StopIteration
    close_cursor(rows)
    false
  rescue StandardError
    rows.error = SQL_FAILURE
    close_cursor(rows)
    false
  end

  def close_cursor(rows)
    return if rows.closed
    rows.db.cursors.delete(rows.object_id)
    rows.closed = true
    rows.current = rows.cursor = nil
    rows.result.free if rows.db.driver == "mysql"
    rows.statement.close unless rows.statement.closed?
    nil
  rescue StandardError
    rows.error = SQL_FAILURE
  end

  def scan_columns(values, dest)
    return SQL_FAILURE unless values && dest.length == values.length
    dest.each_with_index do |ref, i|
      return SQL_FAILURE unless ref.is_a?(Ref)
      current = ref.read.call
      type = ref.type
      type = nil if type == ""
      type ||= case current
               when Integer then "int"
               when String then "string"
               when Float then "float64"
               when true, false then "bool"
               when Row then current.type
               when Ref then "*" + (current.type || "any")
               else "any"
               end
      scan_value(ref, type, values[i])
    end
    nil
  rescue ArgumentError, RangeError, TypeError
    SQL_FAILURE
  end

  # database/sql allocates a fresh pointer on each non-NULL scan, even
  # when conversion of the pointed-to value subsequently fails.
  def scan_value(ref, type, raw, depth = 0)
    raise ArgumentError if depth > 128
    type = value_type(type)
    return ref.write.call(sql_convert(type, raw)) unless type.start_with?("*")
    return ref.write.call(nil) if raw.nil?

    pointer = new_reference(type[1..])
    ref.write.call(pointer)
    scan_value(pointer, pointer.type, raw, depth + 1)
  end

  def sql_convert(type, raw)
    if (parts = SQL_NULL[type])
      key, base = parts
      value = raw.nil? ? zero(base) : sql_convert(base, raw)
      return Row.new(type, {key => value, "Valid" => !raw.nil?})
    end
    return raw if type == "any" || type == "interface{}"
    return nil if raw.nil? && type == "[]byte"
    raise ArgumentError if raw.nil?
    if (range = int_range(type))
      text = raw.to_s
      raise ArgumentError unless text.match?(range.begin.zero? ? /\A[0-9]+\z/ : /\A[+-]?[0-9]+\z/)
      value = Integer(text, 10)
      raise RangeError unless range.cover?(value)
      return value
    end
    case type
    when "string" then raw.to_s.dup.force_encoding(Encoding::UTF_8)
    when "[]byte" then raw.to_s.b
    when "bool"
      case raw.to_s
      when "1", "true", "TRUE", "True", "t", "T" then true
      when "0", "false", "FALSE", "False", "f", "F" then false
      else raise ArgumentError
      end
    when "float64" then Float(raw.to_s)
    else raise ArgumentError
    end
  end
end
