# frozen_string_literal: true

class ShiftedProgram
  Limits = Struct.new(:stream, :limit, :strict, :error)
  BODY_LIMIT = 8_388_608
  BODYLESS_STATUSES = [204, 304].freeze
  REDIRECT_TEXT = {
    301 => "Moved Permanently", 302 => "Found", 303 => "See Other",
    307 => "Temporary Redirect", 308 => "Permanent Redirect"
  }.freeze
  REDIRECT_HTML = { "&" => "&amp;", "<" => "&lt;", ">" => "&gt;", '"' => "&#34;", "'" => "&#39;" }.freeze

  def web_get(obj, key)
    case obj
    when Request
      return obj.method if key == "Method"
      return obj.host if key == "Host"
      return obj.remote_addr if key == "RemoteAddr"
      return obj.url if key == "URL"
      return obj.headers if key == "Header"
      return obj.body if key == "Body"
    when Response
      return ->(*args) { web_call(obj, key, args) } if RESPONSE_METHODS.include?(key)
    when Address
      return obj.path if key == "Path"
      return obj.query if key == "RawQuery"
    else
      return external_get(obj, key)
    end
    raise Unsupported
  end

  def web_call(obj, name, args)
    case obj
    when Mux
      return bind_route(obj, *args) if %w[HandleFunc Handle].include?(name)
    when Request
      return obj.context if name == "Context"
      return obj.dup.tap { |request| request.context = args.fetch(0) } if name == "WithContext"
      return obj.path_values.fetch(args.fetch(0), "") if name == "PathValue"
    when Address
      if name == "Query"
        result = TypedMap.new("map[string][]string")
        URI.decode_www_form(obj.query).each { |k, v| (result[k] ||= []) << v }
        return result
      end
    when Response
      return obj.headers if name == "Header"
      return write_status(obj, args.fetch(0)) if name == "WriteHeader"
      return write_body(obj, args.fetch(0)) if name == "Write"
    when Headers
      return header_call(obj, name, args)
    when StringIO
      return obj.close if name == "Close"
    end
    raise Unsupported
  end

  def header_call(headers, name, args)
    key = args.fetch(0).downcase
    raise Unsupported unless key.match?(/\A[a-z0-9-]+\z/)

    key = Headers.canonical(key)
    case name
    when "Get" then headers.fetch(key, []).first || ""
    when "Values" then headers[key]
    when "Del"
      headers.delete(key)
      nil
    when "Set", "Add"
      value = args.fetch(1)
      raise Unsupported if value.match?(/[\r\n]/)

      headers[key] = [] if name == "Set"
      (headers[key] ||= []) << value
      nil
    else raise Unsupported
    end
  end

  def write_status(res, code)
    raise Unsupported unless (200..599).cover?(code)
    return if res.status

    res.status = code
    res.sent = res.headers.transform_values(&:dup)
    nil
  end

  def write_body(res, value)
    write_status(res, 200)
    return [0, nil] if value.nil? || value.empty?
    return [0, HTTP_BODY_NOT_ALLOWED] if BODYLESS_STATUSES.include?(res.status)

    [res.body.write(value), nil]
  end

  def read_body(stream)
    body = "".b
    loop do
      part, error = read_body_part(stream, BODY_LIMIT + 1 - body.bytesize)
      body << part
      raise Unsupported if body.bytesize > BODY_LIMIT
      return [body, error.equal?(IO_EOF) ? nil : error] if error
    end
  end

  # LimitReader stops at its remaining byte count. MaxBytesReader can
  # probe one more byte, but only if the outer reader asked for it.
  def read_body_part(stream, size, depth = 0)
    raise Unsupported if depth > 128
    unless stream.is_a?(Limits)
      data = stream.read(size)
      return ["".b, IO_EOF] if data.nil? || data.empty?
      return [data.b, nil]
    end
    return ["".b, stream.error] if stream.error
    raise Unsupported unless stream.limit.is_a?(Integer) && stream.limit <= BODY_LIMIT

    remaining = [stream.limit, 0].max
    request = [size, stream.strict ? remaining + 1 : remaining].min
    return ["".b, IO_EOF] if request.zero?

    data, error = read_body_part(stream.stream, request, depth + 1)
    if data.bytesize > remaining
      data = data.byteslice(0, remaining)
      error = StandardError.new("http: request body too large")
    end
    stream.limit = remaining - data.bytesize
    stream.error = error if stream.strict
    [data, error]
  end

  def redirect_url(request, target)
    url = go_string(target)
    raise Unsupported unless url.valid_encoding?
    raise Unsupported if url.match?(/[\x00-\x20\x7f\\]|%(?![0-9a-fA-F]{2})/) || url.start_with?("//")
    if url.start_with?("https://", "http://")
      authority = url.split(%r{[/?#]}, 4).fetch(2)
      host, port = authority.split(":", 2)
      raise Unsupported unless host&.match?(/\A[a-zA-Z0-9-]+(?:\.[a-zA-Z0-9-]+)*\z/)
      raise Unsupported if port && !(port.match?(/\A[0-9]{1,5}\z/) && port.to_i.between?(1, 65_535))

      return url
    end
    raise Unsupported if url.match?(%r{\A[^/?#]*:})

    # net/http joins the original escaped directory, then removes dot
    # segments up to the first question mark. It leaves the query intact.
    unless url.start_with?("/")
      base = request.url.escaped_path
      raise Unsupported unless base.match?(%r{\A/[a-zA-Z0-9._~!$&'()*+,;=:@%\[\]/-]*\z})

      url = base.rpartition("/").first + "/" + url
    end
    path, marker, query = url.partition("?")
    parts = []
    path.split("/").each do |part|
      next if part.empty? || part == "."

      part == ".." ? parts.pop : parts << part
    end
    parts << "" if path.end_with?("/") && !parts.empty?
    "/" + parts.join("/") + marker + query
  end

  def redirect(res, request, target, status)
    text = REDIRECT_TEXT.fetch(status) { raise Unsupported }
    url = redirect_url(request, target)
    headers = call(res, "Header")
    html = !headers.key?("Content-Type") && %w[GET HEAD].include?(request.method)
    location = url.b.gsub(/[\x80-\xff]/n) { |byte| "%%%02x" % byte.ord }
    header_call(headers, "Set", ["Location", location])
    header_call(headers, "Set", ["Content-Type", "text/html; charset=utf-8"]) if html
    call(res, "WriteHeader", status)
    if html && request.method == "GET"
      escaped = url.gsub(/[&<>"']/, REDIRECT_HTML)
      call(res, "Write", %(<a href="#{escaped}">#{text}</a>.\n\n).b)
    end
    nil
  end

  def http_function(name, args)
    case name
    when "NewServeMux" then Mux.new
    when "Handle", "HandleFunc" then bind_route(@default_mux, *args)
    when "ListenAndServe" then throw :listen, args.fetch(1) || @default_mux
    when "MaxBytesReader" then Limits.new(args[1], args[2], true)
    when "Redirect" then redirect(*args)
    when "Error"
      res, message, status = args
      headers = call(res, "Header")
      header_call(headers, "Del", ["Content-Length"])
      header_call(headers, "Set", ["Content-Type", "text/plain; charset=utf-8"])
      header_call(headers, "Set", ["X-Content-Type-Options", "nosniff"])
      call(res, "WriteHeader", status)
      call(res, "Write", "#{message}\n".b)
      nil
    when "NotFound" then http_function("Error", [args.first, "404 page not found", 404])
    else external_invoke("http", name, args)
    end
  end
end
