package sqllinks

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Compare the imported path with the exact module-relative directory.
// A directory basename or a method name alone is never sufficient.
func importPath(web, storage string) (string, bool) {
	home, _, ok := moduleRoot(web)
	if !ok {
		return "", false
	}
	root, dir, ok := moduleRoot(storage)
	if !ok || root != home {
		return "", false
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || strings.Contains("/"+filepath.ToSlash(rel)+"/", "/vendor/") {
		return "", false
	}
	data, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return "", false
	}
	var name string
	for _, line := range strings.Split(string(data), "\n") {
		code, _, _ := strings.Cut(line, "//")
		words := strings.Fields(code)
		if len(words) == 0 || words[0] != "module" {
			continue
		}
		if len(words) != 2 || name != "" || !moduleName.MatchString(words[1]) || !fs.ValidPath(words[1]) {
			return "", false
		}
		name = words[1]
	}
	if name == "" {
		return "", false
	}
	if rel == "." {
		return name, true
	}
	return name + "/" + filepath.ToSlash(rel), true
}

var moduleName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

func moduleRoot(dir string) (string, string, bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", "", false
	}
	dir, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", "", false
	}
	for cur := dir; cur != filepath.Dir(cur); cur = filepath.Dir(cur) {
		info, err := os.Lstat(filepath.Join(cur, "go.mod"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return "", "", false
		}
		return cur, dir, true
	}
	return "", "", false
}
