package callbacks

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/routes"
)

// Invoke only these synthetic fixtures. The analyzer never executes input.
func TestGeneratedCallbacksAgainstRails(t *testing.T) {
	files := map[string]string{
		"controller.rb": string(read(t, "testdata/controller.rb")),
		"unsafe.rb":     "class UnsafeController < ScoresController; include Unknown; end",
	}
	report, err := Inspect(files, []routes.Route{{Target: "scores#show"}, {Target: "unsafe#show"}})
	if err != nil || len(report.Chains) != 2 || len(report.Issues) != 1 {
		t.Fatal(err, report)
	}
	generated, err := Generate(report)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := exec.Command("ruby", "-raction_controller", "-rrack/mock", "-rjson", "-r./testdata/controller", "-e", `
   replies = %w[ok denied skip guest].to_h do |role|
     $events = []
     response = Rack::MockRequest.new(ScoresController.action(:show)).get("/?role="+role)
     [role, {code: response.status, events: $events}]
   end
   puts JSON.generate(replies)
 `).Output()
	if err != nil {
		t.Fatal(err)
	}
	testGenerated(t, generated, expected, "testdata/check.go.txt")
}

func testGenerated(t *testing.T, generated map[string][]byte, expected []byte, probe string) {
	t.Helper()
	dir := t.TempDir()
	generated["expected.json"] = expected
	generated["check_test.go"] = read(t, probe)
	generated["go.mod"] = []byte("module example.invalid/callbacks\n\ngo 1.26\n")
	for file, data := range generated {
		if err := os.WriteFile(filepath.Join(dir, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "-count=1", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
