package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Each input has an independently specified HTTP status and response body.
// The sample JSON responses have one key. Ignore only the final line break.
const cases = `/scale/-2147483648 200 {"value":-6442450938}
/scale/2147483647 200 {"value":6442450947}
/scale/-3 200 {"value":-3}
/scale/0 200 {"value":6}
/step/4 200 {"active":false}
/step/5 200 {"active":true}
/step/6 200 {"active":true}
/scale/2147483648 400 invalid number
/step/-2147483649 400 invalid number
/step/5x 400 invalid number
/scale/1.5 400 invalid number`

func TestHTTPRoundTrip(t *testing.T) {
	for _, start := range []string{"http-go", "rails"} {
		t.Run(start, func(t *testing.T) {
			dir := filepath.Join("..", "..", "testdata", start)
			rails := start == "rails"
			for stage := range 3 {
				checkAPI(t, dir, rails)
				t.Logf("stage %d (%s): %d cases OK", stage, dir, strings.Count(cases, "\n")+1)
				if stage == 2 {
					break
				}
				to := "to-rails"
				if rails {
					to = "to-go"
				}
				next := filepath.Join(t.TempDir(), "converted")
				if err := run([]string{to, dir, next}); err != nil {
					t.Fatal(err)
				}
				dir, rails = next, !rails
			}
		})
	}
}

func checkAPI(t *testing.T, dir string, rails bool) {
	t.Helper()
	var cmd *exec.Cmd
	if rails {
		cmd = exec.CommandContext(t.Context(), "ruby", "-r", "./config/environment", "-rrack/mock", "-e", `
client = Rack::MockRequest.new(Rails.application)
ENV.fetch("CASES").each_line(chomp: true) do |line|
  path, status, body = line.split(" ", 3)
  res = client.get(path)
  abort "#{path}: #{res.status} #{res.body}" unless res.status.to_s == status && res.body.chomp == body
end`)
		cmd.Dir = dir
	} else {
		// Use an isolated ServeMux in a separate test process for each stage.
		temp := t.TempDir()
		for _, path := range []string{filepath.Join(dir, "main.go"), "../../testdata/requests_test.go"} {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(temp, filepath.Base(path)), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		cmd = exec.CommandContext(t.Context(), "go", "test", "-count=1", "main.go", "requests_test.go")
		cmd.Dir = temp
	}
	cmd.Env = append(os.Environ(), "RAILS_ENV=test", "CASES="+cases)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", dir, err, out)
	}
}

func TestExistingOutput(t *testing.T) {
	dir := t.TempDir()
	if err := run([]string{"to-rails", "../../testdata/http-go", dir}); !os.IsExist(err) {
		t.Fatalf("expected existing directory error, got %v", err)
	}
}
