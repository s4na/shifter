package railsparse

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/source/ruby"
)

func TestControllersOnlyPassesSourcesAsData(t *testing.T) {
	dir := t.TempDir()
	const source = "raise 'unexpected execution'"
	if err := os.WriteFile(filepath.Join(dir, "controller.rb"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RUBYOPT", "-r"+filepath.Join(dir, "controller.rb"))
	t.Setenv("RUBYLIB", dir)
	t.Setenv("BUNDLE_GEMFILE", filepath.Join(dir, "Gemfile"))
	sources, err := Controllers(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := ruby.Parse[map[string]string]("controller sources", `
abort unless Dir.pwd == "/" && ENV.values_at("RUBYOPT", "RUBYLIB", "BUNDLE_GEMFILE").all?(&:nil?)
puts STDIN.read`, sources)
	if err != nil || len(files) != 1 || files["controller.rb"] != source {
		t.Fatal(err, files)
	}
}
