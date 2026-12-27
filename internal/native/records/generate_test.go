package records

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/native/values"
)

// Exercise the generated API against a single SQLite connection. Reuse
// the demo's pinned driver without loading any translated application.
func TestGeneratedRecords(t *testing.T) {
	dir := t.TempDir()
	files := Files()
	maps.Copy(files, values.Files())
	for _, path := range []string{"../../../demo/go/go.mod", "../../../demo/go/go.sum", "testdata/records_test.go", "testdata/lifecycle_test.go"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[filepath.Base(path)] = data
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "go", "test", "-mod=readonly", "-count=1", ".")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
