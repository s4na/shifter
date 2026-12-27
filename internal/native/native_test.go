package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Both servers must meet the same independent contract, including denied
// requests and the stored state after a rolled-back update.
func TestNativeAPI(t *testing.T) {
	files, err := ToGo("../../testdata/native")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"cases.json", "schema.sql", "requests.go.txt"} {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if name == "requests.go.txt" {
			name = "requests_test.go"
		}
		files[name] = data
	}
	for name, data := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check, err := filepath.Abs("testdata/check.rb")
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []*exec.Cmd{exec.Command("ruby", check), exec.Command("go", "test", "-mod=readonly", "-count=1", ".")} {
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
		if data, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", cmd.Path, err, data)
		}
	}
}
