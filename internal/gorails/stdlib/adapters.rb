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
    when ["os", "Stderr"] then :stderr
    when ["sql", "ErrNoRows"] then SQL_NO_ROWS
    when ["sql", "ErrTxDone"] then SQL_TX_DONE
    when ["redis", "Nil"] then REDIS_NIL
    when ["http", "DefaultClient"] then OutboundClient.new
    when ["http", "ErrBodyNotAllowed"] then HTTP_BODY_NOT_ALLOWED
    else raise Unsupported
    end
  end

  ClockReading = Data.define(:ticks)

  def external_invoke(pkg, name, args)
    return slog_function(name, args) if pkg == "slog"

    case [pkg, name]
    when ["url", "QueryEscape"], ["url", "PathEscape"]
      raise Unsupported unless args.size == 1 && args.first.is_a?(String)
      url_escape(args.first, name == "QueryEscape")
    when ["url", "QueryUnescape"], ["url", "PathUnescape"]
      raise Unsupported unless args.size == 1 && args.first.is_a?(String)
      url_unescape(args.first, name == "QueryUnescape")
    when ["strconv", "ParseInt"]
      raise Unsupported unless args.size == 3 && args[0].is_a?(String) && args[1].is_a?(Integer) && args[2].is_a?(Integer)
      parse_integer(*args)
    when ["strconv", "FormatInt"]
      value, base = args
      raise Unsupported unless args.size == 2 && value.is_a?(Integer) && int_range("int64").cover?(value)
      raise Unsupported unless base.is_a?(Integer) && base.between?(2, 36)
      value.to_s(base)
    when ["time", "Now"]
      raise Unsupported unless args.empty?
      ClockReading.new(Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond))
    when ["time", "Since"]
      raise Unsupported unless args.size == 1 && args.first.is_a?(ClockReading)
      Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond) - args.first.ticks
    when ["net", "SplitHostPort"]
      raise Unsupported unless args.size == 1 && args.first.is_a?(String)
      split_host_port(args.first)
    when ["reference", "ParseNormalizedNamed"]
      raise Unsupported unless args.size == 1 && args.first.is_a?(String)
      # Only calls discarding the parsed name are supported.
      [nil, valid_reference?(args.first) ? nil : ArgumentError.new("invalid reference format")]
    when ["http", "NewRequestWithContext"]
      raise Unsupported unless args.size == 4
      outbound_request(*args)
    when ["http", "NewRequest"]
      raise Unsupported unless args.size == 3
      outbound_request(nil, *args)
    else raise Unsupported
    end
  end

  # Like net.SplitHostPort, accept empty and nonnumeric ports. Split
  # bytes so an invalid UTF-8 sequence cannot hide a bracket or colon.
  def split_host_port(address)
    match = /\A(?:\[([^\[\]]*)\]|([^:\[\]]*)):([^:\[\]]*)\z/.match(address.b)
    return ["", "", ArgumentError.new("invalid host:port")] unless match
    [(match[1] || match[2]).force_encoding(Encoding::UTF_8), match[3].force_encoding(Encoding::UTF_8), nil]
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
    when URLEscapeError, IntegerParseError
      raise Unsupported unless name == "Error" && args.empty?
      obj.message
    else raise Unsupported
    end
  end
end
