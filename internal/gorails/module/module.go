// Package module locates helper packages under an explicitly selected Go module.
// It never resolves a dependency outside that directory or starts a Go tool.
package module

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	maxManifest = 1 << 20
	maxSource   = 8 << 20
	maxEntries  = 4096
	maxFiles    = 256
)

var (
	errModule  = errors.New("unsupported Go module declaration")
	errPackage = errors.New("invalid local Go package")
	errLimit   = errors.New("local Go source limit exceeded")
	segment    = regexp.MustCompile(`^[A-Za-z0-9_~-][A-Za-z0-9_.~-]*$`)
)

type Module struct {
	root, entry, name string
}

// Open checks the module declaration and the selected entry directory.
// Entry is a slash-separated path relative to root, or "." for root itself.
func Open(root, entry string) (*Module, error) {
	if root == "" || entry != "." && !validPath(entry) {
		return nil, errPackage
	}
	base, err := filepath.Abs(root)
	if err != nil {
		return nil, errPackage
	}
	m := &Module{root: base, entry: entry}
	dir, err := m.directory(".")
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	data, err := read(dir, "go.mod", maxManifest)
	if err != nil {
		return nil, errModule
	}
	m.name, err = declaration(string(data))
	if err != nil {
		return nil, err
	}
	target, err := m.directory(entry)
	if err != nil {
		return nil, err
	}
	defer target.Close()
	if _, err := candidates(target); err != nil {
		return nil, err
	}
	return m, nil
}

func validPath(name string) bool {
	if len(name) > 1024 || !fs.ValidPath(name) {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if !segment.MatchString(part) || strings.HasSuffix(part, ".") || part == "vendor" {
			return false
		}
	}
	_, err := filepath.Localize(name)
	return err == nil
}

// Entry returns the selected package directory for the ordinary source reader.
func (m *Module) Entry() string {
	return filepath.Join(m.root, filepath.FromSlash(m.entry))
}

// Local tests the module path boundary without consulting the filesystem.
// Files separately checks the package and its ancestors.
func (m *Module) Local(importPath string) bool {
	return validPath(importPath) && (importPath == m.name || strings.HasPrefix(importPath, m.name+"/"))
}

func (m *Module) directory(rel string) (*os.Root, error) {
	info, err := os.Lstat(m.root)
	if err != nil || !info.IsDir() {
		return nil, errPackage
	}
	dir, err := os.OpenRoot(m.root)
	if err != nil {
		return nil, errPackage
	}
	if cur, err := dir.Stat("."); err != nil || !os.SameFile(info, cur) {
		dir.Close()
		return nil, errPackage
	}
	if rel == "." {
		return dir, nil
	}
	for step := range strings.SplitSeq(rel, "/") {
		info, err := dir.Lstat(step)
		if err != nil || !info.IsDir() {
			dir.Close()
			return nil, errPackage
		}
		child, err := dir.OpenRoot(step)
		dir.Close()
		if err != nil {
			return nil, errPackage
		}
		dir = child
		cur, err := dir.Stat(".")
		if err != nil || !os.SameFile(info, cur) {
			dir.Close()
			return nil, errPackage
		}
		if _, err := dir.Lstat("go.mod"); !errors.Is(err, fs.ErrNotExist) {
			dir.Close()
			return nil, errPackage
		}
	}
	return dir, nil
}

func read(dir *os.Root, name string, budget int64) ([]byte, error) {
	info, err := dir.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, errPackage
	}
	if info.Size() > budget {
		return nil, errLimit
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, errPackage
	}
	defer f.Close()
	if cur, err := f.Stat(); err != nil || !os.SameFile(info, cur) {
		return nil, errPackage
	}
	data, err := io.ReadAll(io.LimitReader(f, budget+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errPackage
	}
	return data, nil
}
