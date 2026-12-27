package web

import (
	"bytes"
	"os/exec"
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
	"github.com/s4na/shifter/internal/gorails/values"
)

func checkWeb(t *testing.T, test string) {
	t.Helper()
	web := Files()
	cmd := exec.CommandContext(t.Context(), "ruby", "-")
	cmd.Dir = t.TempDir()
	cmd.Stdin = bytes.NewReader(bytes.Join([][]byte{
		values.Files()["values.rb"], program.Files()["dispatch.rb"],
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
