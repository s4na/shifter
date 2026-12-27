class ShiftedProgram
  module ErrorText
    module_function

    ESCAPES = { '"' => '\"', "\\" => "\\\\", "\a" => '\a', "\b" => '\b', "\f" => '\f',
                "\n" => '\n', "\r" => '\r', "\t" => '\t', "\v" => '\v' }.freeze

    # Go quotes invalid bytes independently, even in a partial UTF-8 sequence.
    def quote(text)
      out = +'"'
      text.dup.force_encoding(Encoding::UTF_8).each_char do |char|
        out << escape(char)
      end
      out << '"'
    end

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

  class URLEscapeError < StandardError; end

  def url_escape(text, query)
    unsafe = query ? /[^A-Za-z0-9_.~-]/n : /[^A-Za-z0-9_.~$&+:=@-]/n
    text.b.gsub(unsafe) { |c| query && c == " " ? "+" : "%%%02X" % c.ord }.force_encoding(Encoding::UTF_8)
  end

  def url_unescape(text, query)
    source = text.b
    if (at = source.index(/%(?![0-9A-Fa-f]{2})/n))
      quoted = ErrorText.quote(source.byteslice(at, 3))
      return ["", URLEscapeError.new("invalid URL escape " + quoted)]
    end
    source.tr!("+", " ") if query
    decoded = source.gsub(/%([0-9A-Fa-f]{2})/n) { Regexp.last_match(1).hex.chr }
    [decoded.force_encoding(Encoding::UTF_8), nil]
  end

  SIMPLE_FOLD = [
    # simple fold ranges
  ].each_with_object({}) do |(first, last, stride, delta), table|
    first.step(last, stride) { |n| table[n] = n + delta }
  end.freeze

  def equal_fold(a, b)
    return a.b.casecmp?(b.b) if a.ascii_only? && b.ascii_only?

    right = each_rune(b)
    each_rune(a) do |_, l|
      _, r = right.next
      return false unless SIMPLE_FOLD.fetch(l, l) == SIMPLE_FOLD.fetch(r, r)
    end
    begin
      right.next
      false
    rescue StopIteration
      true
    end
  rescue StopIteration
    false
  end

  def trim_left(text, cutset)
    remove = {}
    each_rune(cutset) { |_, rune| remove[rune] = true }
    each_rune(text) { |i, rune| return text.byteslice(i..) unless remove[rune] }
    ""
  end

  # The empty pattern matches before the first rune, then after every
  # rune (one byte for malformed UTF-8). Other matches are byte-oriented.
  def replace_all(text, old, replacement)
    bytes, pattern, insert = text.b, old.b, replacement.b
    out = +"".b
    offset = 0
    replace = lambda do |at|
      raise Unsupported if out.bytesize + (at - offset) + insert.bytesize > 8_388_608

      out << bytes.byteslice(offset, at - offset) << insert
      offset = at + pattern.bytesize
    end
    if pattern.empty?
      each_rune(text) { |i, _| replace.call(i) }
      replace.call(bytes.bytesize)
    else
      while (at = bytes.index(pattern, offset))
        replace.call(at)
      end
      raise Unsupported if out.bytesize + bytes.bytesize - offset > 8_388_608

      out << bytes.byteslice(offset..)
    end
    out.force_encoding(Encoding::UTF_8)
  end
end
