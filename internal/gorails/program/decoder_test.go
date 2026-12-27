package program

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/gorails/values"
	"github.com/s4na/shifter/internal/gorails/web"
)

func TestJSONDecoderSequence(t *testing.T) {
	dir := t.TempDir()
	files := Files()
	maps.Copy(files, values.Files())
	files["http.rb"] = web.Files()["lib/http.rb"]
	files["rack.rb"] = web.Files()["lib/rack.rb"]
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", `
%w[values values_json rack http functions dispatch].each { |part| require_relative part }

class ShiftedProgram
  def initialize_types; end

  def sequence
    decoder = ->(body) { invoke("json", "NewDecoder", StringIO.new(body)) }
    dst = new_reference("int")
    read = ->(source) { call(source, "Decode", dst) }
    a = decoder.call("1 2 \n")
    b = decoder.call(" 7 8")
    [[a,1],[b,7],[a,2],[b,8]].each do |source, expected|
      raise if read.call(source)
      raise unless deref(dst) == expected
    end
    2.times { raise unless read.call(a).equal?(IO_EOF) }
    raise unless read.call(decoder.call(" \t")).equal?(IO_EOF)
    raise unless deref(dst) == 8
    raise unless invoke("json", "Unmarshal", "1 2", dst)
    raise if invoke("json", "Unmarshal", "4", dst)
    raise unless deref(dst) == 4

    types = decoder.call('"bad"5')
    raise unless read.call(types).is_a?(ArgumentError)
    raise if read.call(types)
    raise unless deref(dst) == 5
    invalid = decoder.call("6 [ 7 8")
    raise if read.call(invalid)
    failure = read.call(invalid)
    raise unless failure.is_a?(ArgumentError) && read.call(invalid).equal?(failure)
    %w[1. 2e-].each { |data| raise unless read.call(decoder.call(data)).is_a?(ArgumentError) }
    raise unless deref(dst) == 6

    mixed = decoder.call('{"x":[1]}nullfalse')
    value = new_reference("any")
    [{"x" => [1]}, nil, false].each do |expected|
      raise if call(mixed, "Decode", value)
      raise unless deref(value) == expected
    end
    raise unless read.call(mixed).equal?(IO_EOF)

    limited = JSONReader.new(Limits.new(StringIO.new("1 2 3"), 3, false))
    raise if read.call(limited) || read.call(limited)
    raise unless deref(dst) == 2 && read.call(limited).equal?(IO_EOF)
    strict = JSONReader.new(Limits.new(StringIO.new("1 2"), 2, true))
    failure = read.call(strict)
    raise unless failure && read.call(strict).equal?(failure)
    begin
      read.call(decoder.call("1" * 8_388_609))
      raise "oversized input accepted"
    rescue Unsupported
    end
  end
end
ShiftedProgram.new.sequence
`)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
