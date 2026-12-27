# frozen_string_literal: true

require "stringio"
require_relative "values"
require_relative "values_json"
require_relative "adapters"
require_relative "integers"
require_relative "logging"
require_relative "reference"

class ShiftedProgram
  def reject_call
    yield
    raise "unsupported call succeeded"
  rescue Unsupported
    nil
  end

  def check_clock
    clock = -> { Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond) }
    before = clock.call
    start = external_invoke("time", "Now", [])
    after = clock.call
    first = external_invoke("time", "Since", [start])
    lower = clock.call
    second = external_invoke("time", "Since", [start])
    raise unless second.between?(lower - after, clock.call - before)
    raise unless first.is_a?(Integer) && first >= 0 && second >= first
    reject_call { external_invoke("time", "Since", [first]) }
  end

  def check_logs
    previous = $stderr
    $stderr = StringIO.new
    handler = external_invoke("slog", "NewJSONHandler", [external_value("os", "Stderr"), nil])
    logger = external_invoke("slog", "New", [handler])
    external_invoke("slog", "SetDefault", [logger])
    external_invoke("slog", "Info", ["paint\nλ", "color", "red", "count", 3])
    external_invoke("slog", "Error", ["stopped", "cause", ArgumentError.new("not ready"), "ok", false])
    external_invoke("slog", "Info", ["repeat", "color", "blue", "color", "red"])
    reject_call { ShiftedProgram.new.external_invoke("slog", "Info", ["unconfigured"]) }
    reject_call { external_invoke("slog", "NewJSONHandler", [:stderr, {}]) }
    reject_call { external_invoke("slog", "Info", ["unpaired", "key"]) }
    reject_call { external_invoke("slog", "Error", ["object", "key", logger]) }

    records = $stderr.string.lines
    raise unless records.size == 3 && records.pop.include?('"color":"blue","color":"red"')
    info, error = records.map { |line| JSON.parse(line) }
    Time.iso8601(info.delete("time"))
    Time.iso8601(error.delete("time"))
    raise unless info == {"level" => "INFO", "msg" => "paint\nλ", "color" => "red", "count" => 3}
    raise unless error == {"level" => "ERROR", "msg" => "stopped", "cause" => "not ready", "ok" => false}
  ensure
    $stderr = previous
  end

  def check_addresses
    { "docs.example:https" => ["docs.example", "https"], ":80" => ["", "80"],
      "[fe80::1%en0]:9" => ["fe80::1%en0", "9"], "[]:" => ["", ""] }.each do |input, pair|
      raise input unless external_invoke("net", "SplitHostPort", [input]) == [*pair, nil]
    end
    ["", "::1:80", "[::1]", "[x:80", "x]:80", "x:8[", "[[x]]:1"].each do |input|
      host, port, err = external_invoke("net", "SplitHostPort", [input])
      raise input unless host == "" && port == "" && err.is_a?(StandardError)
    end
  end

  def check_urls
    %w[QueryEscape QueryUnescape PathEscape PathUnescape].each do |name|
      reject_call { external_invoke("url", name, ["a", "b"]) }
      reject_call { external_invoke("url", name, [nil]) }
    end
  end

  def check_integers
    reject_call { external_invoke("strconv", "ParseInt", ["9", 10]) }
    reject_call { external_invoke("strconv", "ParseInt", [9, 10, 8]) }
    reject_call { external_invoke("strconv", "ParseInt", ["9", "10", 8]) }
    reject_call { external_invoke("strconv", "ParseInt", ["9", 10, nil]) }
    reject_call { external_invoke("strconv", "FormatInt", [1, 10, 8]) }
    reject_call { external_invoke("strconv", "FormatInt", [2**63, 10]) }
    reject_call { external_invoke("strconv", "FormatInt", [1, "16"]) }
    reject_call { external_invoke("strconv", "FormatInt", ["1", 16]) }
    errors = Array.new(2) { external_invoke("strconv", "ParseInt", ["?", 10, 8]).last }
    raise unless errors.all? { |e| e.is_a?(StandardError) } && errors.first != errors.last
  end

  def check_references
    valid = ["ink", "a__b/c---d:v.2", "LAB:6000/a", "[::1]:22/b:_", "a" * 247,
             "a:" + "B" * 128, "r.example/" + "b" * 255, "a:v@sha256:" + "b" * 64,
             "c@sha384:" + "d" * 96, "x@sha512:" + "1" * 128]
    invalid = ["", "a..b", "Upper", "x/Y", "x:", "x:-v", "a///b", "a___b", "r.example:port/c",
               "a\n", "a" * 64, "x" * 248, "a:" + "b" * 129, "r.example/" + "a" * 256,
               "a@sha256:" + "a" * 63, "a@sha256:" + "A" * 64, "a@other:" + "1" * 64]
    valid.each do |input|
      raise input if external_invoke("reference", "ParseNormalizedNamed", [input]).last
    end
    invalid.each do |input|
      raise input unless external_invoke("reference", "ParseNormalizedNamed", [input]).last.is_a?(StandardError)
    end
  end
end

app = ShiftedProgram.new
app.check_clock
app.check_logs
app.check_addresses
app.check_urls
app.check_integers
app.check_references
