package gorails

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectUnsafeTemplateUse(t *testing.T) {
	root := t.TempDir()
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	write("assets/wide.txt", "{{.Ink}}")
	write("main.go", labelServer)
	for _, tc := range []struct{ from, to string }{
		{`"wide.txt"`, `"absent.txt"`},
		{`"wide.txt"`, `ink`},
		{`Ink string`, `Ink int`},
		{`Swatch{Ink:ink}`, `struct{ Code string }{Code:ink}`},
		{`book.ExecuteTemplate(dst,`, `book.Execute(dst,`},
		{`ink :=`, `_ = book.ExecuteTemplate; ink :=`},
		{`"pieces",`, `req.Method,`},
		{`"layout failed"`, `"layout failed", "missing value"`},
	} {
		src := strings.Replace(labelHandlers, tc.from, tc.to, 1)
		if src == labelHandlers {
			t.Fatal("stale fixture")
		}
		write("labels.go", src)
		if _, err := Generate(root); err == nil {
			t.Errorf("accepted %q", tc.to)
		}
	}
}
