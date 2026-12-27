# frozen_string_literal: true

class ShiftedProgram
  JSONWriter = Struct.new(:stream, :error)
  JSONReader = Struct.new(:stream, :reader, :error)
  TextTemplate = Struct.new(:templates)
  RESPONSE_METHODS = %w[Header WriteHeader Write].freeze
  IO_EOF = EOFError.new("EOF").freeze
  Context = Struct.new(:deadline, :canceled) do
    def err
      StandardError.new if canceled || (deadline && Process.clock_gettime(Process::CLOCK_MONOTONIC) >= deadline)
    end
  end

  def initialize
    @default_mux = Mux.new
    @methods, @globals, @types = {}, {}, {}
    initialize_types
  end

  def register(owner, name, function)
    key = [owner, name]
    raise Unsupported if @methods.key?(key)

    @methods[key] = function
  end

  def global(name)
    @globals.fetch(name) { @methods.fetch(["", name]) }
  end

  def get(receiver, name)
    obj = deref(receiver)
    return row_member(receiver, obj, name) if obj.is_a?(Row)

    web_get(obj, name)
  end

  # Keep the original pointer for method calls through an interface.
  # A named ResponseWriter field does not promote its methods.
  def row_member(receiver, row, name)
    return method_value(row.type, receiver, name) if @methods.key?([row.type, name])
    return read_field(row, name) if field?(row, name)
    if RESPONSE_METHODS.include?(name)
      field = row_schema(row.type).find { |_, type, _, embedded| embedded && type == "http.ResponseWriter" }
      return get(row.fields.fetch(field.first), name) if field
    end
    raise Unsupported
  end

  def put(obj, name, value)
    row = deref(obj)
    raise Unsupported unless row.is_a?(Row)

    write_field(row, name, value)
    value
  end

  # Never dispatch an input-derived identifier to a Ruby method.
  def receiver_ref(owner, obj)
    return obj if obj.nil? || obj.is_a?(Ref)

    new_reference(owner, obj)
  end

  def method_value(owner, obj, name)
    ->(*args) { typed_call(owner, obj, name, *args) }
  end

  def typed_call(owner, obj, name, *args)
    @methods.fetch([owner, name]).call(obj, *args)
  end

  # Consume the bounded body once. Syntax and input errors end the stream,
  # while assignment errors leave the decoder ready for the next value.
  def decode_next(decoder, target)
    return decoder.error if decoder.error
    unless decoder.reader
      data, decoder.error = read_body(decoder.stream)
      return decoder.error if decoder.error
      decoder.reader = WireReader.new(data)
    end
    node = decoder.reader.read_next
    return decoder.error = IO_EOF unless node

    decode_json_value(node, target)
  rescue ArgumentError, JSON::ParserError
    decoder.error = ArgumentError.new
  end

  def call(receiver, name, *args)
    obj = deref(receiver)
    case obj
    when Row
      member = row_member(receiver, obj, name)
      return member.call(*args) if member.is_a?(Proc)
    when Proc
      return obj.call(*args) if name == "ServeHTTP" && args.length == 2
    when Request, Response, Address, Headers, Mux, StringIO
      return web_call(obj, name, args)
    when JSONWriter
      if name == "Encode"
        return obj.error if obj.error
        return obj.error = call(obj.stream, "Write", (encode_json(args.fetch(0)) + "\n").b).last
      end
    when JSONReader
      return decode_next(obj, args.fetch(0)) if name == "Decode"
    when TextTemplate
      return execute_text_template(obj, *args) if name == "ExecuteTemplate"
    when Context
      return nil if name == "Value"
      return obj.err if name == "Err"
    when Integer
      return obj.to_f / 1_000_000_000 if name == "Seconds"
    when TypedMap
      return obj.fetch(args[0], []).first || "" if name == "Get" && obj.type == "map[string][]string"
    else
      return external_call(obj, name, args)
    end
    raise Unsupported
  end
end
