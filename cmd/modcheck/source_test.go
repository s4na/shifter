package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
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
	write("main.go", "package main\n")
	write("delete me.go", "package main\n")
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"commit", "-qm", "base"}} {
		if _, err := git(args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove("delete me.go"); err != nil {
		t.Fatal(err)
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
