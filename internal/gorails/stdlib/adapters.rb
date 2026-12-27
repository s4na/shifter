# frozen_string_literal: true

class ShiftedProgram
  HTTP_BODY_NOT_ALLOWED = StandardError.new("http: request method or response status code does not allow body").freeze

  def adapter(type)
    case type
    when "*sql.DB" then database_adapter
    when "*redis.Client" then RedisClient.new
    when "*http.Client" then OutboundClient.new
    else raise Unsupported
    end
  end

  def external_value(pkg, name)
    case [pkg, name]
    when ["sql", "ErrNoRows"] then SQL_NO_ROWS
    when ["sql", "ErrTxDone"] then SQL_TX_DONE
    when ["redis", "Nil"] then REDIS_NIL
    when ["http", "DefaultClient"] then OutboundClient.new
    when ["http", "ErrBodyNotAllowed"] then HTTP_BODY_NOT_ALLOWED
    else raise Unsupported
    end
  end

  def external_call(obj, name, args)
    case obj
    when Database, SQLTransaction then database_call(obj, name, args)
    when SQLRows then cursor_call(obj, name, args)
    when SQLRow
      return obj.error if name == "Err" && args.empty?
      raise Unsupported unless name == "Scan"
      return obj.error if obj.error
      data, obj.data = obj.data, nil
      data ? scan_columns(data, args) : SQL_NO_ROWS
    when SQLResult
      raise Unsupported unless args.empty?
      case name
      when "RowsAffected" then [obj.changes, nil]
      when "LastInsertId" then [obj.last_id, nil]
      else raise Unsupported
      end
    when RedisClient then redis_command(obj, name, args)
    when RedisReply then redis_result(obj, name, args)
    when OutboundClient
      raise Unsupported unless name == "Do" && args.size == 1
      outbound_response(args.first)
    else raise Unsupported
    end
  end
end
