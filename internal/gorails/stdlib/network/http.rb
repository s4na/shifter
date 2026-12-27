# frozen_string_literal: true

require "net/http"
require "stringio"
require "timeout"
require "uri"

class ShiftedProgram
  class OutboundClient; end
  OutboundRequest = Struct.new(:context, :method, :uri, :body, :headers)
  OutboundResponse = Struct.new(:code, :body, :headers, :status)
  HTTP_FAILURE = StandardError.new("http: external request failed").freeze
  TRANSFER_LIMIT = 4 * 1024 * 1024

  # Only explicit destinations are accepted. Do not use suffix matching,
  # environment proxy settings, redirects or a caller-supplied Host header.
  def check_destination(host, port)
    raise ArgumentError unless host.is_a?(String) && host.match?(/\A[a-zA-Z0-9_.:-]+\z/)
    raise ArgumentError unless port.is_a?(Integer) && port.between?(1, 65_535)
    address = host.include?(":") ? "[#{host}]:#{port}" : "#{host}:#{port}"
    allowed = ENV.fetch("SHIFTER_NETWORK", "").split(",").any? { |s| s.strip.casecmp?(address) }
    raise ArgumentError unless allowed
  end

  def bounded_transfer(ctx, &block)
    seconds = 5
    if ctx&.deadline
      seconds = [seconds, ctx.deadline - Process.clock_gettime(Process::CLOCK_MONOTONIC)].min
      raise Timeout::Error unless seconds.positive?
    end
    Timeout.timeout(seconds, &block)
  end

  def external_invoke(pkg, name, args)
    case [pkg, name]
    when ["http", "NewRequestWithContext"]
      raise Unsupported unless args.size == 4
      outbound_request(*args)
    when ["http", "NewRequest"]
      raise Unsupported unless args.size == 3
      outbound_request(nil, *args)
    else raise Unsupported
    end
  end

  def external_get(obj, name)
    case obj
    when OutboundRequest
      case name
      when "Method" then obj.method
      when "Body" then obj.body
      when "Header" then obj.headers
      else raise Unsupported
      end
    when OutboundResponse
      case name
      when "StatusCode" then obj.code
      when "Status" then obj.status
      when "Body" then obj.body
      when "Header" then obj.headers
      else raise Unsupported
      end
    else raise Unsupported
    end
  end

  def outbound_request(ctx, method, target, reader)
    raise ArgumentError unless method.is_a?(String) && target.is_a?(String)
    method = "GET" if method.empty?
    raise ArgumentError unless %w[GET HEAD POST PUT PATCH DELETE OPTIONS].include?(method)
    uri = URI.parse(target)
    raise ArgumentError unless uri.is_a?(URI::HTTP) && !uri.userinfo && !uri.fragment
    raise ArgumentError unless reader.nil? || reader.is_a?(StringIO)
    [OutboundRequest.new(ctx, method, uri, reader, Headers.new), nil]
  rescue ArgumentError, URI::InvalidURIError
    [nil, HTTP_FAILURE]
  end

  def outbound_response(req)
    raise Unsupported unless req.is_a?(OutboundRequest)
    return [nil, req.context.err] if req.context&.err
    uri = req.uri
    check_destination(uri.hostname, uri.port)
    client = Net::HTTP.new(uri.hostname, uri.port, nil)
    client.use_ssl = uri.is_a?(URI::HTTPS)
    client.open_timeout = client.read_timeout = client.write_timeout = 3
    client.max_retries = 0
    message = outgoing_message(req)
    result = nil
    bounded_transfer(req.context) do
      client.request(message) { |response| result = read_response(response) }
    end
    return [nil, req.context.err] if req.context&.err
    [result, nil]
  rescue Unsupported
    raise
  rescue StandardError
    [nil, HTTP_FAILURE]
  end

  def outgoing_message(req)
    body = req.body&.read(TRANSFER_LIMIT + 1)
    raise ArgumentError if body && body.bytesize > TRANSFER_LIMIT
    message = Net::HTTPGenericRequest.new(req.method, !body.nil?, req.method != "HEAD", req.uri.request_uri)
    message.body = body if body
    req.headers.each do |key, list|
      raise ArgumentError unless key.match?(/\A[A-Za-z0-9_-]+\z/)
      raise ArgumentError if %w[host content-length connection transfer-encoding proxy-authorization upgrade].include?(key.downcase)
      message.delete(key)
      list.each do |value|
        raise ArgumentError if value.match?(/[\x00-\x08\x0a-\x1f\x7f]/)
        message.add_field(key, value)
      end
    end
    message
  end

  def read_response(response)
    bytes = +"".b
    response.read_body do |chunk|
      raise IOError if bytes.bytesize + chunk.bytesize > TRANSFER_LIMIT
      bytes << chunk.b
    end
    headers = Headers.new
    response.each_header { |k, _| headers[k.split("-").map(&:capitalize).join("-")] = response.get_fields(k) }
    OutboundResponse.new(response.code.to_i, StringIO.new(bytes), headers, "#{response.code} #{response.message}")
  end
end
