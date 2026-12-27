package pathinputs_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/pathinputs"
)

func save(t *testing.T, dir string, files map[string][]byte) {
	t.Helper()
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func run(t *testing.T, dir, src string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", src)
	cmd.Env = append(os.Environ(), "RAILS_ENV=test")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
}

func TestCheckAgainstGoDecimalParsingAndFallbacks(t *testing.T) {
	report := inspect(t, base, `
 if raw:=req.PathValue("slot");raw==""{fail(w);return}
 id,err:=n.ParseInt(req.PathValue("slot"),10,64)
 if err!=nil{fail(w);return}
 output(w,id,small(req,"slot"),choose(req))
 `)
	if len(report.Inputs) != 4 {
		t.Fatal(report)
	}
	files, err := pathinputs.Generate(report)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var expected [][]any
	for _, text := range []string{
		"", "0", "-0", "+", "-", "+17", "00017", "-004",
		"+-2", "0x12", "1_2", " 4", "4 ", "4\n", "２", "٣", "3/4", "9.5", "#{raise 'wrong'}",
		"9223372036854775807", "-9223372036854775808", "9223372036854775808", "-9223372036854775809",
		"18446744073709551615x", "18446744073709551616x",
		strings.Repeat("0", 5000) + "7", strings.Repeat("9", 5000),
		"-18446744073709551616", "+9223372036854775808", "-9223372036854775809x", "7\x00", "4\t",
	} {
		v, e := strconv.ParseInt(text, 10, 64)
		kind := ""
		if errors.Is(e, strconv.ErrSyntax) {
			kind = "InvalidInteger"
		} else if errors.Is(e, strconv.ErrRange) {
			kind = "IntegerOverflow"
		} else if e != nil {
			t.Fatal(e)
		}
		expected = append(expected, []any{text, v, kind})
	}
	data, err := json.Marshal([]any{report.Inputs, expected})
	if err != nil {
		t.Fatal(err)
	}
	files["cases.json"] = data
	save(t, dir, files)
	run(t, dir, checkValues)
}

const checkValues = `
require_relative "paths"
plans, cases = JSON.parse(File.read("cases.json"))
binding = plans.first.fetch("binding")
raw, num, ignored, multi = plans.map { |x| x.fetch("key") }
name = "action_dispatch.request.path_parameters"
state = {}
get = ShiftedPaths.reader(binding, num)
integer = ShiftedPaths.hook(binding, num)
read_ignored = ShiftedPaths.reader(binding, ignored)
text = ShiftedPaths.hook(binding, raw)
abort "unknown binding" if ShiftedPaths.reader([], num)
abort "unknown key" if ShiftedPaths.reader(binding, "unknown")
abort "missing fallback" if ShiftedPaths.reader(binding, multi)
abort "combined work" if ShiftedPaths.hook(binding, ignored)
abort "missing route parameter" unless integer.call({"slot" => "4"}, state).nil?
cases.each do |input, want, kind|
  env = {name => {slot: input}}
  value = get.call(env, state)
  abort "wrong result" unless value.fetch("value") == want && value.equal?(state.fetch(num))
  error = value.fetch("error")
  actual = error ? error.class.name.split("::").last : ""
  abort "wrong error #{actual}" unless kind == actual
  hooks = integer.call(env, state)
  abort "assignment" unless hooks.fetch("id") == want && hooks.fetch("err").class == error.class
  abort "ignored error" unless read_ignored.call(env, state).fetch("value") == want
  abort "string" unless text.call(env, state).fetch("raw") == input
end
calls = []
reader = ShiftedPaths.reader(binding, multi) do |kind, field, env, state|
  calls << [kind,field]
  state.fetch(field,"")
end
env = {name=>{slot:"7"}}
abort "fallback" unless reader.call(env,state).fetch("value")==7 && calls==[["path","room"],["form","index"]]
calls.clear
state["index"]="0"
abort "zero" unless reader.call(env,state).fetch("value")==0 && calls.length==2
calls.clear
state["room"]="bad"
abort "precedence" unless reader.call(env,state).fetch("error").is_a?(ShiftedPaths::InvalidInteger) && calls.length==1
begin
  reader.call(env,{"room"=>nil})
  abort "nil from provider"
rescue ShiftedPaths::MissingInput
end
begin
  get.call({name=>{"slot"=>"4"}},state)
  abort "merged params"
rescue ShiftedPaths::MissingInput
end
`

func TestRejectMissingOrAmbiguousInput(t *testing.T) {
	for _, entries := range [][]pathinputs.Input{nil, {{Key: "key"}, {Key: "key"}}} {
		if _, err := pathinputs.Generate(pathinputs.Report{Inputs: entries}); err == nil {
			t.Fatal(entries)
		}
	}
}
