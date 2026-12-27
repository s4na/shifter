# frozen_string_literal: true

require "digest"
require "json"
require "rack/utils"

class ShiftedProgram
  DURATIONS = { "Nanosecond" => 1, "Microsecond" => 1000, "Millisecond" => 1_000_000,
                "Second" => 1_000_000_000, "Minute" => 60_000_000_000, "Hour" => 3_600_000_000_000 }.freeze
  METHODS = %w[Get Post Put Patch Delete Head Options Connect Trace].to_h { |verb| ["Method#{verb}", verb.upcase] }.freeze
  STATUS = {
    "StatusOK" => 200, "StatusCreated" => 201, "StatusAccepted" => 202,
    "StatusNoContent" => 204, "StatusMovedPermanently" => 301, "StatusFound" => 302,
    "StatusSeeOther" => 303, "StatusNotModified" => 304,
    "StatusTemporaryRedirect" => 307, "StatusPermanentRedirect" => 308,
    "StatusBadRequest" => 400, "StatusUnauthorized" => 401,
    "StatusForbidden" => 403, "StatusNotFound" => 404, "StatusMethodNotAllowed" => 405,
    "StatusConflict" => 409, "StatusUnprocessableEntity" => 422,
    "StatusInternalServerError" => 500, "StatusServiceUnavailable" => 503
  }.freeze

  def package_value(pkg, name)
    case pkg
    when "io" then return IO_EOF if name == "EOF"
    when "time" then return DURATIONS.fetch(name)
    when "http"
      return METHODS[name] if METHODS.key?(name)
      return STATUS[name] if STATUS.key?(name)
      return @default_mux if name == "DefaultServeMux"
    end
    external_value(pkg, name)
  end

  def bounded_integer(value, type)
    return value unless value.is_a?(Integer)

    cast(int_range(type) ? type : "int", value)
  end

  def builtin(name, args)
    first = args.first
    case name
    when "len"
      return 0 if first.nil?

      first.is_a?(String) ? first.bytesize : first.length
    when "min" then args.min
    when "max" then args.max
    when "delete"
      first&.delete(args.fetch(1))
      nil
    when "append" then append_slice(*args)
    else global(name).call(*args)
    end
  end

  # A Go call with s... passes s unchanged. A positional argument that
  # happens to be a slice must still count as one element of ...any.
  VariadicSlice = Struct.new(:value)

  def variadic_values(args, type)
    return args.first.value if args.length == 1 && args.first.is_a?(VariadicSlice)
    return nil if args.empty?
    return args.pack("C*") if %w[[]byte []uint8].include?(value_type(type))

    values = TypedList.new(type)
    item_type = element(type)
    args.each { |value| values << copy_value(value, item_type) }
    values
  end

  def spread_values(slice)
    return [] if slice.nil?
    return slice.bytes if slice.is_a?(String)
    return slice if slice.is_a?(Array)

    raise Unsupported
  end

  def append_slice(dst, type, items)
    return dst if items.nil? || items.empty?

    # A nil slice has no runtime representation of its element type.
    # A string here is an expanded byte source, never a single list element.
    kind = value_type(type)
    if dst.is_a?(String) || items.is_a?(String) || %w[[]byte []uint8 json.RawMessage].include?(kind)
      bytes = dst.to_s.b + (items.is_a?(String) ? items.b : items.pack("C*"))
      return RawMessage.new(bytes) if kind == "json.RawMessage" || dst.is_a?(RawMessage)

      return bytes
    end
    result = dst&.dup || (kind.start_with?("[]") ? TypedList.new(type) : [])
    item_type = element(result.type) if result.is_a?(TypedList)
    items.each { |item| result << copy_value(item, item_type) }
    result
  end

  def invoke(pkg, name, *args)
    case pkg
    when "" then return builtin(name, args)
    when "http" then return http_function(name, args)
    when "json" then return json_function(name, args)
    when "strings" then return string_function(name, args)
    when "strconv"
      return args[0].to_s if name == "Itoa"
      if name == "Atoi"
        value = args[0]
        valid = value.is_a?(String) && value.match?(/\A[+-]?[0-9]+\z/) && value.to_i.between?(-(2**63), 2**63 - 1)
        return valid ? [value.to_i, nil] : [0, StandardError.new]
      end
    when "errors"
      return args[0] == args[1] if name == "Is"
      return StandardError.new(args[0]) if name == "New"
    when "context"
      return Context.new if %w[Background TODO].include?(name)
      if name == "WithTimeout"
        deadline = Process.clock_gettime(Process::CLOCK_MONOTONIC) + args[1].fdiv(1_000_000_000)
        ctx = Context.new([deadline, args.first.deadline].compact.min)
        return [ctx, -> { ctx.canceled = true }]
      end
    when "io"
      return read_body(args[0]) if name == "ReadAll"
      return Limits.new(args[0], args[1], false) if name == "LimitReader"
      return write_string(*args) if name == "WriteString"
    when "mime"
      if name == "ParseMediaType"
        media = args[0].split(";", 2).first.to_s.strip.downcase
        return ["", nil, StandardError.new] unless media.match?(%r{\A[\w.+-]+/[\w.+-]+\z})

        return [media, Rack::MediaType.params(args[0]), nil]
      end
    when "slices"
      return (args[0] || []).include?(args[1]) if name == "Contains"
    when "sha256"
      if name == "Sum256"
        data = args.fetch(0)
        bytes = Digest::SHA256.digest(data.nil? ? "".b : data).bytes
        return TypedList.new("[32]byte").concat(bytes)
      end
    when "fmt" then return format_function(name, args)
    when "bytes"
      return StringIO.new(args[0]) if name == "NewReader"
    end
    external_invoke(pkg, name, args)
  end

  def json_function(name, args)
    case name
    when "Marshal" then [encode_json(args[0]).b, nil]
    when "Unmarshal" then decode_json(*args)
    when "NewEncoder" then JSONWriter.new(args[0])
    when "NewDecoder" then JSONReader.new(args[0])
    else raise Unsupported
    end
  rescue JSON::GeneratorError, JSON::ParserError => e
    [nil, e]
  end

  def string_function(name, args)
    a, b = args
    case name
    when "Cut"
      before, separator, after = a.b.partition(b.b)
      [before.force_encoding(Encoding::UTF_8), after.force_encoding(Encoding::UTF_8), b.empty? || !separator.empty?]
    when "TrimLeft" then trim_left(a, b)
    when "ReplaceAll" then replace_all(*args)
    when "EqualFold" then equal_fold(a, b)
    when "TrimSpace" then a.gsub(/\A[[:space:]]+|[[:space:]]+\z/, "")
    when "TrimSuffix" then a.delete_suffix(b)
    when "TrimPrefix" then a.delete_prefix(b)
    when "HasPrefix" then a.start_with?(b)
    when "HasSuffix" then a.end_with?(b)
    when "Contains" then a.include?(b)
    when "CutPrefix" then [a.delete_prefix(b), a.start_with?(b)]
    when "ToUpper" then a.upcase
    when "ToLower" then a.downcase
    when "Join" then a.join(b)
    when "Split" then split_string(a, b)
    when "Repeat"
      raise Unsupported unless b.between?(0, 1_000_000) && a.bytesize * b <= 8_388_608

      a * b
    else raise Unsupported
    end
  end

  # Go splits an empty separator at UTF-8 boundaries, preserving each
  # invalid byte. A nonempty separator always denotes literal bytes, even
  # a single space or a fragment of a multibyte character.
  def split_string(text, separator)
    parts = TypedList.new("[]string")
    if separator.empty?
      text.dup.force_encoding(Encoding::UTF_8).each_char { |char| parts << char }
      return parts
    end

    bytes, delimiter = text.b, separator.b
    start = 0
    while (at = bytes.index(delimiter, start))
      parts << bytes.byteslice(start, at - start).force_encoding(Encoding::UTF_8)
      start = at + delimiter.bytesize
    end
    parts << bytes.byteslice(start..).force_encoding(Encoding::UTF_8)
  end

  def write_string(writer, text)
    obj = deref(writer)
    if obj.is_a?(Row) && @string_writers
      mode = @string_writers[obj.type]
      if mode == :value || (mode == :pointer && writer.is_a?(Ref))
        return typed_call(obj.type, writer, "WriteString", text)
      end
    end
    call(writer, "Write", text.b)
  end

  # Go prints byte arrays as numbers by default. Only string and hex
  # formatting treat their elements as a continuous byte sequence.
  def format_operand(value, verb = "v")
    return value unless value.is_a?(TypedList) && value_type(value.type).match?(/\A\[\d+\](?:byte|uint8)\z/)

    return value.pack("C*") if %w[s x X].include?(verb)

    "[" + value.join(" ") + "]"
  end

  def format_function(name, args)
    output = args.shift if %w[Fprint Fprintf Fprintln].include?(name)
    args.map! { |value| format_operand(value) } if %w[Fprint Fprintln].include?(name)
    return call(output, "Write", args.join.b) if name == "Fprint"
    return call(output, "Write", (args.join(" ") + "\n").b) if name == "Fprintln"

    raise Unsupported unless %w[Errorf Sprintf Fprintf].include?(name)

    text = args.shift.gsub(/%(.?)/) do
      key = Regexp.last_match(1)
      next "%" if key == "%"

      value = format_operand(args.shift, key)
      case key
      when "x", "X"
        hex = value.is_a?(String) ? value.unpack1("H*") : value.to_s(16)
        key == "X" ? hex.upcase : hex
      when "v", "d", "s" then value.to_s
      else raise Unsupported
      end
    end
    return call(output, "Write", text.b) if name == "Fprintf"

    name == "Errorf" ? StandardError.new(text) : text
  end
end
