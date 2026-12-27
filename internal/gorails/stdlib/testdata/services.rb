# frozen_string_literal: true
require_relative "values"
require_relative "database"
require_relative "outbound"
require_relative "redis"
require_relative "adapters"

class ShiftedProgram
  Headers = Class.new(Hash)
  Context = Struct.new(:err, :deadline)

  # Test the actual wire format with an in-memory duplex stream.
  class Replies < StringIO
    attr_reader :sent
    def write(data)
      @sent = data
      data.bytesize
    end
  end

  def refused(reason = ArgumentError)
    yield
    raise "unexpected success"
  rescue reason
    nil
  end

  def check_services
    ENV["SHIFTER_NETWORK"] = "docs.example:443,[::1]:9000"
    check_destination("DOCS.example", 443)
    check_destination("::1", 9000)
    refused { check_destination("docs.example", 80) }
    refused { check_destination("sub.docs.example", 443) }
    refused { check_destination("docs.example.", 443) }
    refused { check_destination("other.example", 443) }
    refused(Timeout::Error) { bounded_transfer(Context.new(nil, 0)) { raise "expired" } }
    check_http
    check_redis
  end

  def check_http
    body = StringIO.new("a=4")
    request, err = external_invoke("http", "NewRequestWithContext", [Context.new, "POST", "https://docs.example/view?q=2", body])
    raise err if err
    external_get(request, "Header")["content-type"] = ["text/plain"]
    message = outgoing_message(request)
    raise unless message.method == "POST" && message.body == "a=4" && message.path == "/view?q=2"
    raise unless message["Content-Type"] == "text/plain"
    request.headers["host"] = ["other.example"]
    refused { outgoing_message(request) }
    request.headers.clear
    request.headers["x-example"] = ["x\r\nignored"]
    refused { outgoing_message(request) }
    _, err = external_invoke("http", "NewRequest", ["GET", "file:///ignored", nil])
    raise unless err.equal?(HTTP_FAILURE)
    _, err = external_invoke("http", "NewRequest", ["GET", "https://user@docs.example", nil])
    raise unless err.equal?(HTTP_FAILURE)
    request.context.err = StandardError.new("cancelled")
    _, err = external_call(external_value("http", "DefaultClient"), "Do", [request])
    raise unless err.equal?(request.context.err)

    wire = "HTTP/1.1 202 Accepted\r\nContent-Length: 4\r\nX-Step: first\r\nX-Step: last\r\n\r\nαβ".b
    io = Net::BufferedIO.new(StringIO.new(wire))
    response = Net::HTTPResponse.read_new(io)
    reply = nil
    response.reading_body(io, true) { reply = read_response(response) }
    raise unless external_get(reply, "StatusCode") == 202
    raise unless external_get(reply, "Body").read == "αβ".b
    raise unless external_get(reply, "Header").fetch("X-Step") == %w[first last]
  end

  def check_redis
    input = Replies.new("$4\r\nA\x00\xffB\r\n".b)
    result = redis_send(input, ["GET", "x\r\ny"])
    raise unless input.sent == "*2\r\n$3\r\nGET\r\n$4\r\nx\r\ny\r\n"
    raise unless result == "A\x00\xffB".b
    raise unless redis_send(Replies.new("$-1\r\n"), ["GET", "a"]).nil?
    raise unless redis_send(Replies.new("+OK\r\n"), ["SET", "λ", "β"]) == "OK"
    ["$99999999\r\n", "$2\r\nq\r\n", "-ERR\r\n", "*1\r\n"].each do |bad|
      refused(IOError) { redis_send(Replies.new(bad), ["GET", "x"]) }
    end
    raise unless redis_expiration(0) == []
    raise unless redis_expiration(500) == ["PX", "1"]
    raise unless redis_expiration(30_000_000_000) == ["EX", "30"]
    refused { redis_expiration(-5) }
    reply = RedisReply.new(nil, external_value("redis", "Nil"))
    raise unless external_call(reply, "Bytes", []) == [nil, REDIS_NIL]
    cache = adapter("*redis.Client")
    stopped = Context.new(StandardError.new("cancelled"))
    missed = external_call(cache, "Get", [stopped, "absent"])
    raise unless external_call(missed, "Err", []).equal?(stopped.err)
    external_call(cache, "Close", [])
    raise unless external_call(cache, "Set", [nil, "x", "y", 0]).error.equal?(REDIS_FAILURE)
  end
end

ShiftedProgram.new.check_services
