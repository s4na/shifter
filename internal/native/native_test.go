package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Both servers must meet the same independent contract, including denied
// requests and the stored state after a rolled-back update.
func TestNativeAPI(t *testing.T) {
	files, err := ToGo("../../testdata/native")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cases.json", "schema.sql", "requests.go.txt", "parameters.go.txt"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if base, ok := strings.CutSuffix(name, ".go.txt"); ok {
			name = base + "_test.go"
		}
		files[name] = data
	}
	check, err := filepath.Abs("testdata/check.rb")
	if err != nil {
		t.Fatal(err)
	}
	runFixture(t, files, exec.Command("ruby", check))
}

func TestNativeSchema(t *testing.T) {
	files, err := ToGo("../../testdata/native-schema")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("testdata/bootstrap.go.txt")
	if err != nil {
		t.Fatal(err)
	}
	files["bootstrap_test.go"] = data
	runFixture(t, files)
}

func runFixture(t *testing.T, files map[string][]byte, checks ...*exec.Cmd) {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	checks = append(checks, exec.Command("go", "test", "-mod=readonly", "-count=1", "."))
	for _, cmd := range checks {
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", cmd.Path, err, data)
		}
	}
}
