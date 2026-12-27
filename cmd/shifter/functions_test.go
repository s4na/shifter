package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGoFunctionSelection(t *testing.T) {
	root := moduleTree(t, "")
	fixture(t, root, "cmd/paint/more.go", "package paint\n\nfunc adjust(value int) int { return value * 2 + 1 }")
	var buf bytes.Buffer
	audit := func(args ...string) error {
		buf.Reset()
		args = append([]string{"--audit"}, args...)
		return nativeCommand(append(args, "--package", "cmd/paint", "to-rails", root), &buf)
	}
	if err := audit(); err != nil || strings.Contains(buf.String(), "adjust") || !strings.Contains(buf.String(), `"kind":"function"`) {
		t.Fatalf("lost skipped function: %v %s", err, &buf)
	}
	normal := buf.String()
	if err := audit("--reject-skipped"); err == nil || buf.String() != normal {
		t.Fatal("accepted a skipped Go function")
	}
	if err := audit("--reject-skipped", "--all-functions"); err != nil {
		t.Fatalf("failed to include unused functions: %v %s", err, &buf)
	}
	var r struct {
		All          bool `json:"all_functions"`
		Routes       int
		Declarations struct {
			Complete           bool
			Functions, Methods int
			Skipped            []any
		}
	}
	if json.Unmarshal(buf.Bytes(), &r) != nil || !r.All || r.Routes != 1 || !r.Declarations.Complete ||
		r.Declarations.Functions != 3 || r.Declarations.Methods != 0 || r.Declarations.Skipped == nil || len(r.Declarations.Skipped) != 0 {
		t.Fatalf("wrong declaration count: %s", &buf)
	}
	dst := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"native", "--all-functions", "--package", "cmd/paint", "to-rails", root, dst}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dst, "shifter-native.json"))
	if err != nil || !bytes.Contains(raw, []byte(`"all_functions":true`)) {
		t.Fatalf("missing generation option: %v %s", err, raw)
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-r./lib/program", "-e", `print ShiftedProgram.new.global("adjust").call(20)`)
	cmd.Dir = dst
	if result, err := cmd.CombinedOutput(); err != nil || string(result) != "41" {
		t.Fatalf("unusable added function: %v %s", err, result)
	}
}

func TestRejectPartialGoProgram(t *testing.T) {
	root := moduleTree(t, "")
	fixture(t, root, "cmd/paint/extra.go", "package paint\nfunc extra() { go extra() }")
	dst := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"native", "--all-functions", "--package", "cmd/paint", "to-rails", root, dst}); err == nil {
		t.Fatal("accepted partial Go program")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("wrote a partial Go program")
	}
}
