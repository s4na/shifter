package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/modcheck"
)

func TestCheckWorkingFilesAgainstGit(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR"} {
		if _, set := os.LookupEnv(name); set {
			t.Skip("test needs a separate Git repository")
		}
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.invalid")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.invalid")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("main.go", "package main\n//go:embed internal\nvar files string\n")
	if err := os.MkdirAll("internal/child/assets", 0700); err != nil {
		t.Fatal(err)
	}
	write("internal/child/go.mod", "module example.invalid/child\n")
	write("internal/child/data.go", "package data\n//go:embed assets\nvar text string\n")
	write("internal/child/assets/body.rb.txt", "one\ntwo\n")
	write("delete me.go", "package main\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-qm", "base"}} {
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove("delete me.go"); err != nil {
		t.Fatal(err)
	}
	// Removing an inner module affects only the working tree. Its files
	// now also belong to the outer embed pattern.
	if err := os.Remove("internal/child/go.mod"); err != nil {
		t.Fatal(err)
	}
	for _, revision := range []struct {
		read func() (map[string][]byte, error)
		want int
	}{
		{func() (map[string][]byte, error) { return baseFiles("HEAD") }, 4},
		{workingFiles, 8},
	} {
		files, err := revision.read()
		if err != nil {
			t.Fatal(err)
		}
		report, err := modcheck.Inspect(files)
		if err != nil {
			t.Fatal(err)
		}
		root, err := report.Focus(".")
		if err != nil || root.WithEmbedded != revision.want {
			t.Fatal(root, err)
		}
		child, err := report.Focus("internal/child")
		if _, counted := report.Files["internal/child/go.mod"]; err != nil || child.WithEmbedded != 5 || counted {
			t.Fatal(child, report.Files, err)
		}
	}
	var log bytes.Buffer
	if ok, err := run(&log, "HEAD", false); !ok || err != nil {
		t.Fatal(err, log.String())
	}
	write("new file.go", "package main\n"+strings.Repeat("//\n", 500))
	if ok, err := run(&log, "HEAD", false); ok || err != nil || !strings.Contains(log.String(), "new file.go: file lines 501") {
		t.Fatal(err, log.String())
	}
	if _, err := run(&log, "--help", false); err == nil {
		t.Fatal("missing base accepted")
	}
	if err := os.Symlink("main.go", "link.go"); err == nil {
		if _, err := workingFiles(); err == nil {
			t.Fatal("followed symlink")
		}
	}
}
