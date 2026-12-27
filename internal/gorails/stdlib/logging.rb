# frozen_string_literal: true

require "time"

class ShiftedProgram
  LOG_SCALARS = [String, Integer, Float, TrueClass, FalseClass, NilClass].freeze
  JSONLogHandler = Data.define(:stream)
  StructuredLogger = Data.define(:handler)

  def slog_function(name, args)
    case name
    when "NewJSONHandler"
      raise Unsupported unless args == [:stderr, nil]
      JSONLogHandler.new($stderr)
    when "New"
      raise Unsupported unless args.size == 1 && args.first.is_a?(JSONLogHandler)
      StructuredLogger.new(args.first)
    when "SetDefault"
      raise Unsupported unless args.size == 1 && args.first.is_a?(StructuredLogger)
      @logger = args.first
      nil
    when "Info", "Error"
      raise Unsupported unless @logger && args.first.instance_of?(String) && args.size.odd?
      write_log_record(@logger.handler.stream, name.upcase, *args)
    else raise Unsupported
    end
  end

  # Emit one complete record per write. A hash would lose repeated keys.
  def write_log_record(stream, level, message, *attrs)
    fields = ["time", Time.now.iso8601(9), "level", level, "msg", message, *attrs]
    line = fields.each_slice(2).map do |key, value|
      raise Unsupported unless key.instance_of?(String)
      value = value.message if value.is_a?(StandardError)
      raise Unsupported unless LOG_SCALARS.include?(value.class)
      json_wire(key, 0) + ":" + json_wire(value, 0)
    end
    stream.write("{" + line.join(",") + "}\n")
    nil
  rescue IOError, SystemCallError
    # slog.Info and slog.Error ignore handler write errors.
    nil
  end
end
