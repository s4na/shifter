# frozen_string_literal: true

require "socket"
require "openssl"
require "timeout"
require "uri"

class ShiftedProgram
  RedisClient = Struct.new(:closed)
  RedisReply = Struct.new(:value, :error)
  REDIS_NIL = StandardError.new("redis: nil").freeze
  REDIS_FAILURE = StandardError.new("redis: external command failed").freeze

  def redis_command(client, name, args)
    if name == "Close" && args.empty?
      client.closed = true
      return nil
    end
    get = name == "Get" && args.size == 2
    raise Unsupported unless get || (name == "Set" && args.size == 4)
    ctx, key, value, ttl = args
    return RedisReply.new(nil, ctx.err) if ctx&.err
    raise ArgumentError unless key.is_a?(String) && !client.closed
    cmd = get ? ["GET", key] : ["SET", key, value, *redis_expiration(ttl)]
    result = bounded_transfer(ctx) { redis_exchange(cmd) }
    return RedisReply.new(nil, ctx.err) if ctx&.err
    RedisReply.new(result, result.nil? ? REDIS_NIL : nil)
  rescue Unsupported
    raise
  rescue StandardError
    RedisReply.new(nil, REDIS_FAILURE)
  end

  def redis_result(reply, name, args)
    raise Unsupported unless args.empty?
    case name
    when "Bytes" then [reply.value&.b, reply.error]
    when "Result" then [(reply.value || "").dup.force_encoding(Encoding::UTF_8), reply.error]
    when "Val" then (reply.value || "").dup.force_encoding(Encoding::UTF_8)
    when "Err" then reply.error
    else raise Unsupported
    end
  end

  def redis_expiration(ns)
    raise ArgumentError unless ns.is_a?(Integer) && ns >= 0
    return [] if ns.zero?
    return ["EX", (ns / 1_000_000_000).to_s] if (ns % 1_000_000_000).zero?
    ["PX", [ns / 1_000_000, 1].max.to_s]
  end

  def redis_exchange(command)
    uri = URI.parse(ENV.fetch("SHIFTER_REDIS_URL"))
    raise ArgumentError unless %w[redis rediss].include?(uri.scheme) && !uri.query && !uri.fragment
    raise ArgumentError unless uri.path.match?(/\A(?:\/[0-9]*)?\z/)
    host, port = uri.hostname, uri.port || 6379
    check_destination(host, port)
    Socket.tcp(host, port, connect_timeout: 3) do |tcp|
      io = uri.scheme == "rediss" ? redis_tls(tcp, host) : tcp
      if uri.userinfo
        user = URI::DEFAULT_PARSER.unescape(uri.user.to_s)
        password = URI::DEFAULT_PARSER.unescape(uri.password.to_s)
        redis_send(io, user.empty? ? ["AUTH", password] : ["AUTH", user, password])
      end
      db = uri.path.delete_prefix("/").to_i
      redis_send(io, ["SELECT", db.to_s]) unless db.zero?
      redis_send(io, command)
    ensure
      io&.close unless io == tcp
    end
  end

  def redis_tls(tcp, host)
    context = OpenSSL::SSL::SSLContext.new
    context.set_params
    ssl = OpenSSL::SSL::SSLSocket.new(tcp, context)
    ssl.hostname = host
    ssl.connect
    ssl.post_connection_check(host)
    ssl
  end

  # One request and one bounded RESP2 response. Never send cache keys
  # or values as inline commands, even when they contain line breaks.
  def redis_send(io, words)
    payload = +"*#{words.length}\r\n".b
    words.each do |word|
      raise ArgumentError unless word.is_a?(String) && word.bytesize <= TRANSFER_LIMIT
      payload << "$#{word.bytesize}\r\n" << word.b << "\r\n"
    end
    io.write(payload)
    line = io.gets("\r\n", 128)
    unless words.first == "GET"
      raise IOError unless line == "+OK\r\n"
      return "OK"
    end
    return nil if line == "$-1\r\n"
    match = /\A\$([0-9]{1,9})\r\n\z/.match(line.to_s)
    raise IOError unless match && (size = match[1].to_i) <= TRANSFER_LIMIT
    bytes = io.read(size)
    raise IOError unless bytes && bytes.bytesize == size && io.read(2) == "\r\n"
    bytes.b
  end
end
