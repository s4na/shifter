# frozen_string_literal: true

class ShiftedProgram
  JSONWriter = Struct.new(:stream)
  JSONReader = Struct.new(:stream, :reader, :error)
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

  def get(obj, name)
    obj = deref(obj)
    if obj.is_a?(Row)
      return read_field(obj, name) if field?(obj, name)
      return ->(*args) { typed_call(obj.type, obj, name, *args) } if @methods.key?([obj.type, name])

      raise Unsupported
    end
    web_get(obj, name)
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

  def call(obj, name, *args)
    obj = deref(obj)
    case obj
    when Row
      return typed_call(obj.type, obj, name, *args) if @methods.key?([obj.type, name])
      return read_field(obj, name).call(*args) if field?(obj, name)
    when Proc
      return obj.call(*args) if name == "ServeHTTP" && args.length == 2
    when Request, Response, Address, Headers, Mux, StringIO
      return web_call(obj, name, args)
    when JSONWriter
      return write_body(obj.stream, encode_json(args.fetch(0)) + "\n").last if name == "Encode"
    when JSONReader
      return decode_next(obj, args.fetch(0)) if name == "Decode"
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
