package main

import (
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeAuditCLI(t *testing.T) {
	// Run main in this test binary so the exit code and both streams are observable.
	if os.Getenv("SHIFTER_TEST_AUDIT_CLI") == "1" {
		os.Args = append([]string{"shifter"}, flag.Args()...)
		main()
		os.Exit(0)
	}
	root := t.TempDir()
	fixture(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "spindles", to: ->(_) { [200, { "content-type" => "application/json" }, ["[]"]] } if Rails.env.production?
end`)
	fixture(t, root, "spindle.go", "package sample\nfunc init() { panic(\"spindle\") }")
	dst := filepath.Join(root, "spindle-output")
	for _, tc := range []struct {
		name   string
		args   []string
		exit   int
		result string
	}{
		{"production", []string{"--production", "to-go", root}, 0, "generated"},
		{"unresolved condition", []string{"to-go", root}, 1, "blocked"},
		{"unsupported Go", []string{"to-rails", root}, 1, "blocked"},
		{"production on Go", []string{"--production", "to-rails", root}, 1, ""},
		{"destination", []string{"to-go", root, dst}, 1, ""},
		{"missing input", []string{"to-rails", dst}, 1, ""},
		{"unknown target", []string{"spindle", root}, 1, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"-test.run=^TestNativeAuditCLI$", "--", "native", "--audit"}, tc.args...)
			cmd := exec.CommandContext(t.Context(), os.Args[0], args...)
			cmd.Env = append(os.Environ(), "SHIFTER_TEST_AUDIT_CLI=1")
			cmd.Dir = root
			var stderr strings.Builder
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tc.exit || (stderr.Len() == 0) != (tc.exit == 0) {
				t.Fatalf("expected exit %d, got %v, stderr %q", tc.exit, err, stderr.String())
			}
			for _, stream := range []string{string(out), stderr.String()} {
				if strings.Contains(stream, root) || strings.Contains(stream, "spindle") {
					t.Fatal("CLI disclosed input details")
				}
			}
			if tc.result == "" {
				if len(out) != 0 {
					t.Fatalf("unexpected report on invalid arguments: %s", out)
				}
				return
			}
			var report struct {
				Result     string
				Production bool
				Routes     int
			}
			if err := json.Unmarshal(out, &report); err != nil || report.Result != tc.result {
				t.Fatalf("unexpected report: %s (%v)", out, err)
			}
			if tc.result == "generated" && (!report.Production || report.Routes != 1) {
				t.Fatalf("production route missing: %s", out)
			}
		})
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("unexpected audit destination: %v", err)
	}
}

func TestRejectSkippedClasses(t *testing.T) {
	root := t.TempDir()
	fixture(t, root, "config/routes.rb", `Rails.application.routes.draw do
  get "spindles", to: ->(_) { [200, { "content-type" => "application/json" }, ["[]"]] }
end`)
	var out strings.Builder
	strict := []string{"--audit", "--reject-skipped", "--production", "to-go", root}
	if err := nativeCommand(strict, &out); err != nil {
		t.Fatalf("rejected HTTP-only source: %v", err)
	}
	fixture(t, root, "app/other.rb", "class SpindleJob < ActiveJob::Base; def perform; end; end")
	out.Reset()
	if err := nativeCommand(strict, &out); err == nil {
		t.Fatal("accepted skipped class")
	}
	checked := out.String()
	out.Reset()
	if err := nativeCommand([]string{"--audit", "--production", "to-go", root}, &out); err != nil ||
		out.String() != checked || !strings.Contains(checked, `"result":"generated"`) || !strings.Contains(checked, `"kind":"job"`) {
		t.Fatalf("lost HTTP result: %v %s", err, checked)
	}
	for _, args := range [][]string{
		{"--audit", "--reject-skipped", "to-rails", root},
		{"--reject-skipped", "to-go", root, filepath.Join(root, "dst")},
	} {
		out.Reset()
		if err := nativeCommand(args, &out); err == nil || out.Len() > 0 {
			t.Fatal("accepted invalid option combination")
		}
	}
}
