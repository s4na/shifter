// Package ruby reads static source text and runs trusted Ruby syntax readers.
// Input applications never supply a program, working directory or load path.
package ruby

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"unicode/utf8"
)

// Scan selects files below a directory, or individual files named with
// the suffix. Optional permits absent roots, never links or special files.
type Scan struct {
	Suffix   string
	Optional bool
	Skip     map[string]string
}

func (s Scan) Read(dir *os.Root, paths ...string) (map[string]string, error) {
	files := map[string]string{}
	for _, name := range paths {
		err := s.checkRoot(dir, name)
		if s.Optional && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		err = fs.WalkDir(dir.FS(), name, func(file string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("unexpected symlink: %s", file)
			}
			if d.IsDir() || !strings.HasSuffix(file, s.Suffix) {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("expected regular file: %s", file)
			}
			if _, ok := s.Skip[file]; ok {
				return nil
			}
			src, err := dir.ReadFile(file)
			if err != nil {
				return err
			}
			if !utf8.ValidString(file) || !utf8.Valid(src) {
				return fmt.Errorf("expected UTF-8: %s", file)
			}
			files[file] = string(src)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// WalkDir can follow a link at the root of a walk. Check its ancestors
// as well, including links to other directories inside the same checkout.
func (s Scan) checkRoot(dir *os.Root, name string) error {
	if s.Suffix == "" || !fs.ValidPath(name) {
		return fmt.Errorf("invalid source selection")
	}
	part := ""
	for _, node := range strings.Split(name, "/") {
		part = path.Join(part, node)
		info, err := dir.Lstat(part)
		if err != nil {
			return err
		}
		file := part == name && strings.HasSuffix(name, s.Suffix)
		if file && !info.Mode().IsRegular() || !file && !info.IsDir() {
			return fmt.Errorf("unexpected source kind: %s", part)
		}
	}
	return nil
}
