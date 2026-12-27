package catalog

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/s4na/shifter/internal/views"
	"github.com/s4na/shifter/internal/views/jbuilder"
)

// Only select an unambiguous template. A locale, variant or second
// handler for the same virtual path can change what Action View loads.
func templates(root string, dir *os.Root) (*views.Report, error) {
	if _, err := dir.Lstat("app/views"); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	report, err := jbuilder.Inspect(root)
	if err != nil || len(report.Views) == 0 {
		return nil, err
	}
	names := map[string]int{}
	virtual := func(name string) string {
		stem, _, _ := strings.Cut(path.Base(name), ".")
		return path.Join(path.Dir(name), stem)
	}
	err = fs.WalkDir(dir.FS(), "app/views", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			names[virtual(strings.TrimPrefix(name, "app/views/"))]++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for name := range report.Views {
		if names[virtual(name)] != 1 {
			delete(report.Views, name)
		}
	}
	report.Issues = nil
	return &report, nil
}
