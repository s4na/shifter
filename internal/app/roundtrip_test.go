package app

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestApplicationRoundTrip(t *testing.T) {
	for _, tc := range []struct{ source, first, back, main string }{
		{"go", "to-rails", "to-go", "config/environment.rb"},
		{"rails", "to-go", "to-rails", "main.go"},
	} {
		t.Run(tc.source, func(t *testing.T) {
			plan, err := Inspect(tc.first, filepath.Join("..", "..", "demo", tc.source))
			if err != nil || len(plan.Endpoints) != 2 || len(plan.Issues) > 0 {
				t.Fatal(err, plan)
			}
			output, err := Generate(tc.first, plan, false)
			if err != nil {
				t.Fatal(err)
			}
			write := func(t *testing.T, files map[string][]byte) string {
				t.Helper()
				dir := t.TempDir()
				for name, b := range files {
					file := filepath.Join(dir, name)
					if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(file, b, 0600); err != nil {
						t.Fatal(err)
					}
				}
				return dir
			}
			// Check both targets, even when the original source is itself Go.
			next := output
			for _, direction := range []string{tc.back, tc.first} {
				reopened, err := Inspect(direction, write(t, next))
				if err != nil {
					t.Fatal(err)
				}
				next, err = Generate(direction, reopened, false)
				if err != nil {
					t.Fatal(err)
				}
			}
			if !reflect.DeepEqual(output, next) {
				t.Fatal("output changed on a second pass")
			}
			for _, name := range []string{tc.main, "shifter.json", "extra.rb", "deleted", "metadata", "link"} {
				t.Run(name, func(t *testing.T) {
					dir := write(t, output)
					switch name {
					case "deleted":
						err = os.Remove(filepath.Join(dir, "shifter.json"))
					case "link":
						err = os.Symlink(tc.main, filepath.Join(dir, "linked"))
					case "metadata":
						// Target names disappear from the executable after binding.
						// An edit affecting only the report must still be detected.
						b := bytes.Replace(output["shifter.json"], []byte(`      "target": "`), []byte(`      "target": "other-`), -1)
						if bytes.Equal(b, output["shifter.json"]) {
							t.Fatal("unchanged metadata")
						}
						err = os.WriteFile(filepath.Join(dir, "shifter.json"), b, 0600)
					default:
						err = os.WriteFile(filepath.Join(dir, name), append(bytes.Clone(output[name]), '\n'), 0600)
					}
					if err != nil {
						t.Fatal(err)
					}
					if _, err := Inspect(tc.back, dir); err == nil {
						t.Fatal("modified generated input accepted")
					}
				})
			}
		})
	}
}
