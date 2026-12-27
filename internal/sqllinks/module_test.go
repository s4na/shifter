package sqllinks

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModuleBoundary(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "http"), filepath.Join(root, "storage")
	for _, dir := range []string{a, b} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	name := filepath.Join(root, "go.mod")
	write := func(path, mod string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(mod), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(name, "module example.invalid/sample // comment\n")
	if path, ok := importPath(a, b); !ok || path != "example.invalid/sample/storage" {
		t.Fatal(path, ok)
	}
	write(filepath.Join(b, "go.mod"), "module example.invalid/sample/storage\n")
	if _, ok := importPath(a, b); ok {
		t.Fatal("crossed a module boundary")
	}
	write(name, "module ../other\n")
	if _, ok := importPath(a, root); ok {
		t.Fatal("accepted a relative module")
	}
	write(name, "module example.invalid/desk\n")
	if err := os.Symlink(name, filepath.Join(a, "go.mod")); err != nil {
		t.Skip(err)
	}
	if _, _, ok := moduleRoot(a); ok {
		t.Fatal("followed a symlink")
	}
}
