package stdlib

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/gorails/values"
)

func checkAdapter(t *testing.T, test string) {
	t.Helper()
	dir := t.TempDir()
	files := Files()
	maps.Copy(files, values.Files())
	example, err := os.ReadFile(filepath.Join("testdata", test))
	if err != nil {
		t.Fatal(err)
	}
	files["check.rb"] = example
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "check.rb")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "SHIFTER_NETWORK=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func TestSQLAdapters(t *testing.T) {
	checkAdapter(t, "database.rb")
}

func TestServiceAdapters(t *testing.T) {
	checkAdapter(t, "services.rb")
}

func TestServerAdapters(t *testing.T) {
	checkAdapter(t, "packages.rb")
}
