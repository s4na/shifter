package module

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"os"
	"path"
	"slices"
	"strings"
)

// Files returns the local helper's host-selected syntax trees in filename
// order. Files in a caller-supplied FileSet have synthetic names so a
// diagnostic cannot accidentally reveal the directory or import path.
func (m *Module) Files(pos *token.FileSet, importPath string) ([]*ast.File, error) {
	if pos == nil || !m.Local(importPath) || !validPath(importPath) {
		return nil, errPackage
	}
	rel := "."
	if importPath != m.name {
		rel = strings.TrimPrefix(importPath, m.name+"/")
	}
	if strings.EqualFold(rel, m.entry) || !visible(rel, m.entry) {
		return nil, errPackage
	}
	dir, err := m.directory(rel)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	names, err := candidates(dir)
	if err != nil {
		return nil, err
	}
	files := []*ast.File{}
	remaining := int64(maxSource)
	for _, name := range names {
		data, err := read(dir, name, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= int64(len(data))
		ctx := build.Default
		ctx.OpenFile = func(string) (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(data)), nil
		}
		match, err := ctx.MatchFile(".", name)
		if err != nil {
			return nil, errPackage
		}
		if !match {
			continue
		}
		label := fmt.Sprintf("helper%d.go", len(files)+1)
		file, err := parser.ParseFile(pos, label, data, parser.ParseComments)
		if err != nil || file.Name.Name == "main" || file.Name.Name == "_" ||
			len(files) > 0 && file.Name.Name != files[0].Name.Name {
			return nil, errPackage
		}
		files = append(files, file)
	}
	if len(files) == 0 {
		return nil, errPackage
	}
	return files, nil
}

// An internal package can only be used from its parent subtree.
func visible(rel, entry string) bool {
	for dir := rel; dir != "."; dir = path.Dir(dir) {
		if path.Base(dir) == "internal" {
			parent := path.Dir(dir)
			return parent == "." || entry == parent || strings.HasPrefix(entry, parent+"/")
		}
	}
	return true
}

// Bound the listing and all candidate source, including files later
// excluded by build tags. Never read from a symlink or a special file.
func candidates(dir *os.Root) ([]string, error) {
	f, err := dir.Open(".")
	if err != nil {
		return nil, errPackage
	}
	defer f.Close()
	entries, err := f.ReadDir(maxEntries + 1)
	if err != nil && err != io.EOF {
		return nil, errPackage
	}
	if len(entries) > maxEntries {
		return nil, errLimit
	}
	var names []string
	var size int64
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || e.IsDir() {
			continue
		}
		info, err := dir.Lstat(name)
		if err != nil || !info.Mode().IsRegular() {
			return nil, errPackage
		}
		if len(names) >= maxFiles || info.Size() > maxSource-size {
			return nil, errLimit
		}
		names = append(names, name)
		size += info.Size()
	}
	slices.Sort(names)
	return names, nil
}
