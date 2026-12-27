package web

import (
	"bytes"
	"os/exec"
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
	"github.com/s4na/shifter/internal/gorails/stdlib"
	"github.com/s4na/shifter/internal/gorails/values"
)

func checkWeb(t *testing.T, test string) {
	t.Helper()
	web := Files()
	cmd := exec.CommandContext(t.Context(), "ruby", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = bytes.NewReader(bytes.Join([][]byte{
		values.Files()["values.rb"], program.Files()["dispatch.rb"],
		stdlib.Files()["adapters.rb"],
		web["lib/rack.rb"], web["lib/http.rb"], []byte(test),
	}, []byte("\n")))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestRequestPath(t *testing.T) {
	checkWeb(t, `
app = ShiftedProgram.allocate
env = {"REQUEST_METHOD" => "GET", "PATH_INFO" => "/a%20b+c/%252F/%2F/%E9%9B%AA",
       "QUERY_STRING" => "q=a+b%20c", "action_dispatch.request.path_parameters" => {key: "%2F"}}
req = app.from_rack(env)
url = app.get(req, "URL")
raise unless app.get(url, "Path") == "/a b+c/%2F///雪"
raise unless app.get(url, "RawQuery") == "q=a+b%20c"
raise unless app.call(req, "PathValue", "key") == "%2F"
begin
  app.from_rack(env.merge("PATH_INFO" => "/bad%2"))
  raise "accepted incomplete escape"
rescue ShiftedProgram::Unsupported
end
`)
}

func TestResponseBodyNotAllowed(t *testing.T) {
	checkWeb(t, `
app = ShiftedProgram.allocate
response = -> { ShiftedProgram::Response.new(nil, ShiftedProgram::Headers.new, StringIO.new("".b), nil) }
[204, 304].each do |code|
  res = response.call
  app.call(res, "WriteHeader", code)
  raise unless app.call(res, "Write", "".b) == [0, nil]
  count, err = app.call(res, "Write", "x".b)
  raise unless count == 0 && err && err.equal?(app.external_value("http", "ErrBodyNotAllowed"))
  raise unless res.status == code && res.body.string.empty?
end
res = response.call
raise unless app.call(res, "Write", nil) == [0, nil] && res.status == 200
raise unless app.call(res, "Write", "x".b) == [1, nil] && res.body.string == "x"
`)
}
