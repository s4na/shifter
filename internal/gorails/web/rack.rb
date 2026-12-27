# frozen_string_literal: true

require "stringio"
require "uri"

class ShiftedProgram
  class Headers < Hash
    def self.canonical(key)
      key.split("-", -1).map(&:capitalize).join("-")
    end
  end
  Mux = Class.new(Hash)
  Request = Struct.new(:method, :headers, :url, :body, :path_values, :host, :context, :remote_addr)
  Response = Struct.new(:status, :headers, :body, :sent)
  Address = Struct.new(:path, :query, :escaped_path)

  def serve(route, env)
    mux = build_mux
    raise Unsupported unless mux.is_a?(Mux) && mux.keys == REGISTRATIONS

    fn = mux.fetch(route.values_at("method", "path"))
    req = from_rack(env)
    res = Response.new(nil, Headers.new, StringIO.new("".b), nil)
    fn.call(res, req)
    headers = (res.sent || res.headers).transform_keys(&:downcase).transform_values { |vs| vs.one? ? vs.first : vs }
    body = res.body.string
    code = res.status || 200
    if BODYLESS_STATUSES.include?(code)
      headers.delete("content-type")
      headers.delete("content-length")
      body = ""
    elsif !body.empty?
      headers["content-type"] ||= "text/plain; charset=utf-8"
    end
    [code, headers, req.method == "HEAD" ? [] : [body]]
  rescue StandardError, SystemStackError
    [500, {}, []]
  ensure
    close_adapters
  end

  # Rebuild the closure graph for each request. No writes or credentials
  # from a previous request can survive in generated package state.
  def build_mux
    owner, name = FACTORY
    if owner.empty?
      return invoke("", name) unless name == "main"

      return catch(:listen) do
        invoke("", name)
        raise Unsupported
      end
    end
    fields = @types.fetch(owner)
    # A single SHIFTER_DATABASE cannot distinguish multiple database fields.
    raise Unsupported if fields.count { |_, type,| type == "*sql.DB" } > 1

    instance = zero(owner)
    fields.each do |field, type, _, _|
      case type
      when "*sql.DB", "*redis.Client", "*http.Client"
        write_field(instance, field, adapter(type))
      when "string"
        value = ENV.fetch("SHIFTER_FIELD_#{field}")
        raise Unsupported if value.empty?

        write_field(instance, field, value)
      else
        raise Unsupported
      end
    end
    typed_call(owner, instance, name)
  end

  def go_string(value)
    String.new(value).force_encoding(Encoding::UTF_8)
  end

  # Rack may omit the peer port. Do not infer it from the server port
  # or from client-supplied forwarding headers.
  def remote_addr(env)
    host = go_string(env["REMOTE_ADDR"].to_s)
    port = env["REMOTE_PORT"].to_s
    return host if host.empty? || port.empty?

    host = "[#{host}]" if host.include?(":") && !host.start_with?("[")
    "#{host}:#{port}"
  end

  def from_rack(env)
    headers = Headers.new
    env.each do |key, value|
      next unless key.start_with?("HTTP_") || %w[CONTENT_TYPE CONTENT_LENGTH].include?(key)

      name = key.delete_prefix("HTTP_").tr("_", "-").downcase
      next if name == "host"

      headers[Headers.canonical(name)] = [go_string(value)] if value.is_a?(String)
    end
    # Rack's PATH_INFO is escaped. Go's URL.Path decodes it once, preserving literal plus signs.
    path = env.fetch("PATH_INFO").b
    raise Unsupported if path.match?(/%(?![0-9a-fA-F]{2})/)

    url = Address.new(go_string(URI::DEFAULT_PARSER.unescape(path)), go_string(env.fetch("QUERY_STRING", "")), go_string(path))
    values = env.fetch("action_dispatch.request.path_parameters", {}).transform_keys(&:to_s).transform_values { |v| go_string(v.to_s) }
    Request.new(env.fetch("REQUEST_METHOD"), headers, url, env["rack.input"] || StringIO.new,
                values, go_string(env.fetch("HTTP_HOST", "")), Context.new, remote_addr(env))
  end

  def bind_route(mux, pattern, fn)
    method, path = pattern.split(/[ \t]+/, 2)
    path = path == '/{$}' ? "/" : path.gsub(/\{(\w+)(\.\.\.)?\}/) { ($2 ? "*" : ":") + $1 }
    key = [method, path]
    raise Unsupported if mux.key?(key) || !fn.is_a?(Proc)

    mux[key] = fn
    nil
  end
end
