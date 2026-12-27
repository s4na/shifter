package ruby_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"testing"

	"github.com/s4na/shifter/internal/source/ruby"
)

func openRoot(t *testing.T) *os.Root {
	t.Helper()
	dir, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dir.Close() })
	return dir
}

func TestScanOnlyExpectedUTF8Sources(t *testing.T) {
	dir := openRoot(t)
	if err := dir.MkdirAll("app/models/extra", 0700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"controller.rb": "class Handler; end", "app/models/extra/note.rb": "class Note; end", "app/models/skip.rb": "skipped", "app/models/icon.png": "\xff",
	} {
		if err := dir.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	scan := ruby.Scan{Suffix: ".rb", Optional: true, Skip: map[string]string{"app/models/skip.rb": ""}}
	files, err := scan.Read(dir, "absent", "controller.rb", "app/models")
	if err != nil || !maps.Equal(files, map[string]string{"controller.rb": "class Handler; end", "app/models/extra/note.rb": "class Note; end"}) {
		t.Fatal(files, err)
	}
	scan.Optional = false
	if _, err := scan.Read(dir, "absent"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err := dir.WriteFile("app/models/bad.rb", []byte{255}, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := scan.Read(dir, "app/models"); err == nil {
		t.Fatal("accepted invalid text")
	}
}

func TestLinksAtAnyDepthAreNotSources(t *testing.T) {
	dir := openRoot(t)
	if err := dir.MkdirAll("lib/models", 0700); err != nil {
		t.Fatal(err)
	}
	if err := dir.Symlink("lib", "app"); err != nil {
		t.Fatal(err)
	}
	if err := dir.Symlink("absent", "lib/models/other.rb"); err != nil {
		t.Fatal(err)
	}
	scan := ruby.Scan{Suffix: ".rb", Optional: true}
	for _, path := range []string{"app", "app/models", "app/absent", "lib/models", "lib/models/other.rb", "../lib"} {
		if _, err := scan.Read(dir, path); err == nil {
			t.Errorf("accepted %s", path)
		}
	}
}

func TestParseReceivesOnlyJSONAndPreservesNumbers(t *testing.T) {
	for _, key := range []string{"RUBYOPT", "RUBYLIB", "BUNDLE_GEMFILE", "RUBYGEMS_GEMDEPS"} {
		t.Setenv(key, "unexpected")
	}
	const reader = `require "json"
abort unless Dir.pwd == "/" && %w[RUBYOPT RUBYLIB BUNDLE_GEMFILE RUBYGEMS_GEMDEPS].none? { |k| ENV.key?(k) }
puts JSON.generate([JSON.parse(STDIN.read), 9007199254740993])`
	data, err := ruby.Parse[[]any]("round trip", reader, "raise 'must remain data'")
	if err != nil || len(data) != 2 || data[0] != "raise 'must remain data'" || data[1] != json.Number("9007199254740993") {
		t.Fatal(data, err)
	}
	for _, program := range []string{`puts "null\nnull"`, `puts "{}"; abort "failed"`, `puts "[] trailing"`} {
		if _, err := ruby.Parse[any]("invalid", program, nil); err == nil {
			t.Errorf("accepted %s", program)
		}
	}
}
