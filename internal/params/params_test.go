package params

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, path string, data []byte) {
	t.Helper()
	name := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
}

const controller = `class LabelsController < ActionController::API
  def legacy
    params.require(:label).permit(:name, :price, :shown, :at, tags: [], box: [:code], parts: [[:note]])
  end

  def strict
    params.expect(label: [:name, :price, :shown, :at, tags: [], box: [:code], parts: [[:note]]])
  end

  def plain
    params.permit("name", accessories: { color: :code })
  end

  def scalar
    params.expect(:shown)
  end

  def several
    params.expect(:name, accessories: [[:color]])
  end

  def many
    params.expect(items: [])
  end
end
`

// Use the real request parser, including the default removal of nil array
// elements. Only the synthetic controller above is loaded, in an isolated dir.
const oracle = `
require "action_controller"
require "rack/mock"
require "json"
require_relative "controller"
cases = {
  legacy: [], strict: [],
  plain: [{name: "red", id: 3, accessories: {color: {code: 4, hidden: true}}}, {name: [1]}, {}],
  scalar: [{shown: false}, {shown: 0}, {shown: "  "}, {shown: {}}, {shown: [1]}, {shown: nil}, {}],
  several: [{name: "sky", accessories: [1, {color: "blue", id: 1}]}, {name: "missing"}, {name: false, accessories: []}],
  many: [{items: [1, false, nil, "ok"]}, {items: [{}]}, {items: []}]
}
[
  nil, false, true, 0, [], [1], "text", " ", {}, {unknown: "ok"},
  {name: "blue", price: 9007199254740993, hidden: true, shown: false, tags: [nil, 1, "x"]},
  {name: nil, price: [2], tags: [1, {unknown: true}], box: {code: "z", extra: "x"}},
  {box: [{code: "c"}, 1], parts: [{note: "x", extra: true}, 4, {hidden: true}]},
  {box: {"-2" => {code: 4}, "code" => 1}, parts: {"0" => {note: "x"}, "a" => {note: "other"}}},
  {parts: {note: 1}, box: [], tags: []}, {"at(1i)" => 2024, "at(2i)" => 5, "at(x)" => "x"},
].each do |label|
  cases[:legacy] << {label: label}
  cases[:strict] << {label: label}
end
cases[:legacy] << {}
cases[:strict] << {}
rows = []
cases.each do |name, bodies|
  bodies.each do |body|
    env = Rack::MockRequest.env_for("/", method: "POST", input: JSON.generate(body), "CONTENT_TYPE"=>"application/json")
    controller = LabelsController.new
    controller.params = ActionDispatch::Request.new(env).request_parameters
    row = {name: name, body: body}
    begin
      row[:value] = controller.public_send(name).as_json
    rescue ActionController::ParameterMissing
      row[:error] = "missing"
    rescue NoMethodError => error
      raise unless error.name == :permit
      row[:error] = "shape"
    end
    rows << row
  end
end
puts JSON.generate(rows)
`

const compare = `package params

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

func TestTranslatedFilters(t *testing.T) {
	var cases []struct {
		Name  string
		Body  json.RawMessage
		Value any
		Error string
	}
	data, err := os.ReadFile("cases.json")
	if err != nil {
		t.Fatal(err)
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		got, err := Filter(c.Name, c.Body)
		want := map[string]error{"missing": ErrMissing, "shape": ErrShape}[c.Error]
		if err != want || !reflect.DeepEqual(got, c.Value) {
			t.Errorf("%s %s = %#v, %v want %#v, %v", c.Name, c.Body, got, err, c.Value, want)
		}
		obj, err := Object(c.Name, c.Body)
		fields, ok := c.Value.(map[string]any)
		if want == nil && !ok {
			want = ErrShape
		}
		if err != want || !reflect.DeepEqual(obj, fields) {
			t.Errorf("Object %s %s = %#v, %v want %#v, %v", c.Name, c.Body, obj, err, fields, want)
		}
	}
}

func TestInvalidInput(t *testing.T) {
	if _, err := Filter("unknown", []byte("{}")); err != ErrUnknown {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "null", "1", "[]", "{}{}", "{", "{\"name\":1,\"name\":2}", "{\"name\":\"\xff\"}", "{\"name\":[false,]}"} {
		if _, err := Filter("plain", []byte(bad)); err != ErrInvalidJSON {
			t.Errorf("accepted %q: %v", bad, err)
		}
	}
}
`

func TestRailsAndGoFilters(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "controller.rb", []byte(controller))
	r, err := Rails(dir)
	if err != nil || len(r.Filters) != 6 || len(r.Issues) != 0 {
		t.Fatal(r, err)
	}
	files, err := Generate(r, false)
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	if err := json.Unmarshal(files["params.json"], &report); err != nil || len(report.Filters) != 6 {
		t.Fatal(report, err)
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-e", oracle)
	cmd.Dir = dir
	cases, err := cmd.Output()
	if failure, ok := err.(*exec.ExitError); ok {
		t.Fatal(err, string(failure.Stderr))
	}
	if err != nil {
		t.Fatal(err)
	}
	var observations []json.RawMessage
	if err := json.Unmarshal(cases, &observations); err != nil || len(observations) != 50 {
		t.Fatalf("reference cases: %d, %v", len(observations), err)
	}
	target := t.TempDir()
	write(t, target, "go.mod", []byte("module example.invalid/filters\n\ngo 1.26\n"))
	write(t, target, "params.go", files["params.go"])
	write(t, target, "params_test.go", []byte(compare))
	write(t, target, "cases.json", cases)
	test := exec.CommandContext(t.Context(), "go", "test", "-mod=readonly", "-vet=all", "./...")
	test.Dir = target
	test.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	if out, err := test.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}

func TestUnsupportedFilterExpressions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RUBYOPT", "-rmissing_startup_hook")
	write(t, dir, "app/controllers/labels_controller.rb", []byte(`raise "input must never run"
class LabelsController
  def ok
    params.permit(:title)
  end

  def dynamic
    params.require(:card).permit(*fields)
    params.permit!
    params.expect!(card: [:name])
    params.permit(options: {})
    params.expect(card: [:name, "name"])
    params.expect(card: ["#{custom}"])
    params.require(:card).permit(:title).merge(level: 4)
    params.require(:card)
    params.expect(card: [:name]) { raise }
    params.require(root).permit(:title)
    params&.permit(:title)
    params[:nested].permit(:title)
  end

  def shadow(params)
    params.permit(:title)
  end
end
`))
	write(t, dir, "app/controllers/extra.rb", []byte("def ok; self.params.expect(:enabled); end"))
	r, err := Rails(dir)
	if err != nil || len(r.Filters) != 2 || len(r.Issues) != 13 {
		t.Fatal(r, err)
	}
	if r.Filters[0].Name != "ok" || r.Filters[1].Name != "ok_2" {
		t.Fatal(r.Filters)
	}
	for _, issue := range r.Issues {
		if issue.File == "" || issue.Line <= 0 || issue.Reason == "" {
			t.Fatal(issue)
		}
	}
	if _, err := Generate(r, false); err == nil {
		t.Fatal("expected strict generation to fail")
	}
	files, err := Generate(r, true)
	if err != nil || strings.Contains(string(files["params.go"]), "custom") {
		t.Fatal(err)
	}
	r.Filters = nil
	if _, err := Generate(r, true); err == nil {
		t.Fatal("generated empty package")
	}
}

func TestInvalidControllerFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := Rails(dir); err == nil {
		t.Fatal("no controllers")
	}
	write(t, dir, "controller.rb", []byte("class X <"))
	if _, err := Rails(dir); err == nil {
		t.Fatal("invalid syntax")
	}
	target := t.TempDir()
	if err := os.Symlink(filepath.Join(dir, "controller.rb"), filepath.Join(target, "controller.rb")); err != nil {
		t.Fatal(err)
	}
	if _, err := Rails(target); err == nil {
		t.Fatal("unexpected symlink")
	}
}
