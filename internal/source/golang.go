// Package source reads application files without importing the applications.
package source

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"os"
	"strings"
)

// GoFiles parses one package for the host build without loading modules.
func GoFiles(root string, pos *token.FileSet) ([]*ast.File, error) {
	return goFiles(root, pos, parser.SkipObjectResolution)
}

// GoFilesWithComments retains directives for callers that inspect embedded data.
func GoFilesWithComments(root string, pos *token.FileSet) ([]*ast.File, error) {
	return goFiles(root, pos, parser.ParseComments|parser.SkipObjectResolution)
}

func goFiles(root string, pos *token.FileSet, mode parser.Mode) ([]*ast.File, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	entries, err := fs.ReadDir(dir.FS(), ".")
	if err != nil {
		return nil, err
	}
	ctx := build.Default
	ctx.OpenFile = func(path string) (io.ReadCloser, error) { return dir.Open(path) }

	var files []*ast.File
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") ||
			strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") || entry.IsDir() {
			continue
		}
		if !entry.Type().IsRegular() {
			return nil, fmt.Errorf("expected a regular Go file: %s", name)
		}
		match, err := ctx.MatchFile(".", name)
		if err != nil {
			return nil, err
		}
		if !match {
			continue
		}
		src, err := dir.ReadFile(name)
		if err != nil {
			return nil, err
		}
		f, err := parser.ParseFile(pos, name, src, mode)
		if err != nil {
			return nil, err
		}
		if len(files) != 0 && files[0].Name.Name != f.Name.Name {
			return nil, fmt.Errorf("expected a single Go package")
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no buildable Go files")
	}
	return files, nil
}
