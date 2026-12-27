package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"

	"github.com/s4na/shifter/internal/source"
)

const appFormat = "shifter-app-v1"

type document struct {
	Format string `json:"format"`
	Target string `json:"target"`
	Plan
}

func seal(files map[string][]byte, direction string) {
	name, comment := "main.go", "//"
	if direction == "to-rails" {
		name, comment = "config/environment.rb", "#"
	}
	files[name] = fmt.Appendf(files[name], "%s shifter.json SHA-256: %x\n", comment, sha256.Sum256(files["shifter.json"]))
}

// The report alone is insufficient evidence of an application's behavior.
// Re-emit every file and accept only an unmodified generated directory. The
// digest pins diagnostics too, including routes omitted in partial mode.
func generated(dir *os.Root, direction string) (Plan, bool, error) {
	data, err := source.OptionalFile(dir, "shifter.json")
	if err != nil {
		return Plan{}, true, err
	}
	if data == nil {
		// Without this check the Rails route reader could recognize the
		// embedded router even after the application report was deleted.
		for _, file := range []string{"main.go", "config/environment.rb"} {
			b, err := source.OptionalFile(dir, file)
			if err != nil {
				return Plan{}, true, err
			}
			if bytes.Contains(b, []byte("shifter.json SHA-256:")) {
				return Plan{}, true, fmt.Errorf("missing shifter.json")
			}
		}
		return Plan{}, false, nil
	}
	var doc document
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil || doc.Format != appFormat || doc.Target == direction ||
		(doc.Target != "to-rails" && doc.Target != "to-go") || (doc.Origin != "rails" && doc.Origin != "go") {
		return Plan{}, true, fmt.Errorf("invalid or incompatible shifter.json")
	}
	expected, err := Generate(doc.Target, doc.Plan, true)
	if err != nil {
		return Plan{}, true, err
	}
	dirs := map[string]bool{".": true}
	for name := range expected {
		for p := path.Dir(name); p != "."; p = path.Dir(p) {
			dirs[p] = true
		}
	}
	err = fs.WalkDir(dir.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && dirs[name] {
			return nil
		}
		want, ok := expected[name]
		if !ok || !d.Type().IsRegular() {
			return fmt.Errorf("unexpected generated application entry: %s", name)
		}
		got, err := dir.ReadFile(name)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("generated application file differs: %s", name)
		}
		delete(expected, name)
		return nil
	})
	if err != nil {
		return Plan{}, true, err
	}
	if len(expected) > 0 {
		return Plan{}, true, fmt.Errorf("incomplete generated application")
	}
	return doc.Plan, true, nil
}
