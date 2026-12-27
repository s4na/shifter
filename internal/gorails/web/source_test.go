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
	lib := stdlib.Files()
	cmd := exec.CommandContext(t.Context(), "ruby", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = bytes.NewReader(bytes.Join([][]byte{
		values.Files()["values.rb"], program.Files()["dispatch.rb"],
		lib["adapters.rb"], lib["database.rb"],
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

func TestRemoteAddrWithContext(t *testing.T) {
	checkWeb(t, `
app = ShiftedProgram.allocate
env = {"REQUEST_METHOD" => "GET", "PATH_INFO" => "/", "SERVER_PORT" => "80",
       "HTTP_X_FORWARDED_FOR" => "192.0.2.2"}
[
  [nil, nil, ""],
  ["192.0.2.1", nil, "192.0.2.1"],
  ["192.0.2.1", "5151", "192.0.2.1:5151"],
  ["2001:db8::1", 5151, "[2001:db8::1]:5151"],
  ["[2001:db8::1]", "5151", "[2001:db8::1]:5151"],
  ["2001:db8::1", nil, "2001:db8::1"]
].each do |ip, port, expected|
  req = app.from_rack(env.merge("REMOTE_ADDR" => ip, "REMOTE_PORT" => port))
  ctx = ShiftedProgram::Context.new
  copy = app.call(req, "WithContext", ctx)
  raise unless app.get(req, "RemoteAddr") == expected && app.get(copy, "RemoteAddr") == expected
  raise unless app.call(copy, "Context").equal?(ctx) && !app.call(req, "Context").equal?(ctx)
end
`)
}

func TestRedirectWriter(t *testing.T) {
	// Rack strips HEAD bodies, but a Go wrapper can observe a spurious Write.
	checkWeb(t, `
app = ShiftedProgram.allocate
request = app.from_rack("REQUEST_METHOD" => "HEAD", "PATH_INFO" => "/here")
response = -> { ShiftedProgram::Response.new(nil, ShiftedProgram::Headers.new, StringIO.new("".b), nil) }
res = response.call
app.http_function("Redirect", [res, request, "there", 302])
raise unless res.sent["Content-Type"] == ["text/html; charset=utf-8"] && res.body.string.empty?

request.method = "GET"
res = response.call
res.headers["Content-Type"] = [""]
app.http_function("Redirect", [res, request, "/next", 301])
raise unless res.sent["Content-Type"] == [""] && res.sent["Location"] == ["/next"] && res.body.string.empty?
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

func TestFactoryDatabaseCount(t *testing.T) {
	checkWeb(t, `
class ShiftedProgram
  FACTORY = ["Store", "routes"]
  FIELDS = [["primary", "*sql.DB", nil, false]]

  def initialize_types
    @types["Store"] = FIELDS
    register("Store", "routes", ->(store) {
      raise unless get(store, "primary").is_a?(Database)
      Mux.new
    })
  end
end
raise unless ShiftedProgram.new.build_mux.is_a?(ShiftedProgram::Mux)
ShiftedProgram::FIELDS << ["archive", "*sql.DB", nil, false]
begin
  ShiftedProgram.new.build_mux
  raise "two database fields share one database setting"
rescue ShiftedProgram::Unsupported
end
`)
}
