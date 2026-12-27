# frozen_string_literal: true

class ShiftedProgram
  class IntegerParseError < StandardError
    ESCAPES = { '"' => '\"', "\\" => "\\\\", "\a" => '\a', "\b" => '\b', "\f" => '\f',
                "\n" => '\n', "\r" => '\r', "\t" => '\t', "\v" => '\v' }.freeze

    def initialize(text, reason)
      @text = text
      @reason = reason
    end

    # ParseInt returns a distinct *NumError even for identical inputs.
    def ==(other)
      equal?(other)
    end

    # Quote only if a caller asks for the error message. A malformed byte
    # is escaped independently, even inside an otherwise valid UTF-8 string.
    def to_s
      out = +'strconv.ParseInt: parsing "'
      @text.dup.force_encoding(Encoding::UTF_8).each_char do |char|
        out << escape(char)
      end
      out << '": ' << @reason
    end

    private

    def escape(char)
      return format('\x%02x', char.getbyte(0)) unless char.valid_encoding?
      return ESCAPES[char] if ESCAPES.key?(char)
      return char if char.match?(/[ \p{L}\p{M}\p{N}\p{P}\p{S}]/)

      case char.ord
      when 0..127 then format('\x%02x', char.ord)
      when 128..65535 then format('\u%04x', char.ord)
      else format('\U%08x', char.ord)
      end
    end
  end

  def parse_integer(text, base, bits)
    source = text.b
    negative = source.start_with?("-")
    source = source.byteslice(1..) if negative || source.start_with?("+")
    return [0, IntegerParseError.new(text, "invalid syntax")] if source.empty?
    return [0, IntegerParseError.new(text, "invalid base #{base}")] unless base.zero? || base.between?(2, 36)
    return [0, IntegerParseError.new(text, "invalid bit size #{bits}")] unless bits.between?(0, 64)

    bits = 64 if bits.zero?
    magnitude = integer_magnitude(source, base, (1 << bits) - 1)
    return [0, IntegerParseError.new(text, "invalid syntax")] unless magnitude

    limit = 1 << (bits - 1)
    value = negative ? -magnitude : magnitude
    return [value, nil] if value.between?(-limit, limit - 1)

    [value.clamp(-limit, limit - 1), IntegerParseError.new(text, "value out of range")]
  end

  PREFIX_BASES = { "0b" => 2, "0o" => 8, "0x" => 16 }.freeze
  INTEGER_DIGITS = Array.new(256).tap do |table|
    36.times do |digit|
      letter = digit.to_s(36)
      table[letter.ord] = table[letter.upcase.ord] = digit
    end
  end.freeze

  # Go scans an unsigned magnitude first. Unsigned overflow stops the scan
  # before later syntax checks, while signed overflow waits for all digits.
  def integer_magnitude(source, base, maximum)
    auto = base.zero?
    if auto
      prefix = PREFIX_BASES[source.byteslice(0, 2).downcase] if source.bytesize > 2
      base = prefix || (source.start_with?("0") ? 8 : 10)
      source = source.byteslice(2..) if prefix
    end
    value = 0
    after_digit = prefix
    misplaced = false
    source.each_byte do |byte|
      if auto && byte == 95 # underscore
        misplaced ||= !after_digit
        after_digit = false
        next
      end
      digit = INTEGER_DIGITS[byte]
      return unless digit && digit < base
      value = value * base + digit
      return maximum if value > maximum
      after_digit = true
    end
    value if after_digit && !misplaced
  end
end
