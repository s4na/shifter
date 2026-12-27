// Package assets reads a bounded set of embedded text templates without
// importing the source package or running its templates.
package assets

import (
	"fmt"
	"go/ast"
	"go/token"
	"io"
	"maps"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Bundle struct {
	Pattern   string
	Templates map[string][]Part // ExecuteTemplate uses the base filename.
}

type Part struct {
	Text  string
	Field string
}

// Load takes the files selected for the build, parsed with comments. Match
// actual directives, including misplaced ones, never source string contents.
func Load(root string, files []*ast.File, pos *token.FileSet) (map[string]Bundle, error) {
	bundles := map[string]Bundle{}
	for _, file := range files {
		docs := map[*ast.CommentGroup]*ast.GenDecl{}
		for _, decl := range file.Decls {
			if d, ok := decl.(*ast.GenDecl); ok && d.Doc != nil {
				docs[d.Doc] = d
			}
		}
		for _, group := range file.Comments {
			for _, comment := range group.List {
				rest, ok := strings.CutPrefix(comment.Text, "//go:embed")
				if !ok || (rest != "" && rest[0] != ' ' && rest[0] != '\t') {
					continue
				}
				name := variable(file, docs[group])
				pattern := strings.TrimSpace(rest)
				subdir, glob := strings.CutSuffix(pattern, "/*")
				if name == "" || bundles[name].Pattern != "" || !strings.HasPrefix(rest, " ") || !glob || !simpleName.MatchString(subdir) {
					return nil, fmt.Errorf("unsupported go:embed at line %d: expected one directory/* on an embed.FS variable", pos.PositionFor(comment.Pos(), false).Line)
				}
				bundles[name] = Bundle{Pattern: pattern}
			}
		}
	}
	if len(bundles) == 0 {
		return nil, nil
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	remaining := budget{files: 128, bytes: 1 << 20}
	for _, name := range slices.Sorted(maps.Keys(bundles)) {
		bundle := bundles[name]
		bundle.Templates, err = remaining.read(dir, strings.TrimSuffix(bundle.Pattern, "/*"))
		if err != nil {
			return nil, fmt.Errorf("embedded templates for %s: %w", name, err)
		}
		bundles[name] = bundle
	}
	return bundles, nil
}

func variable(file *ast.File, decl *ast.GenDecl) string {
	if decl == nil || decl.Tok != token.VAR || decl.Lparen.IsValid() || len(decl.Specs) != 1 {
		return ""
	}
	spec := decl.Specs[0].(*ast.ValueSpec)
	if len(spec.Names) != 1 || spec.Names[0].Name == "_" || len(spec.Values) != 0 {
		return ""
	}
	sel, ok := spec.Type.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "FS" {
		return ""
	}
	id, ok := sel.X.(*ast.Ident)
	if !ok || id.Name == "_" {
		return ""
	}
	name := ""
	for _, imp := range file.Imports {
		full, err := strconv.Unquote(imp.Path.Value)
		local := path.Base(full)
		if imp.Name != nil {
			local = imp.Name.Name
		}
		if local != id.Name {
			continue
		}
		if err != nil || full != "embed" || name != "" {
			return ""
		}
		name = spec.Names[0].Name
	}
	return name
}

var simpleName = regexp.MustCompile(`^[A-Za-z0-9_-]+([.][A-Za-z0-9_-]+)*$`)

type budget struct {
	files int
	bytes int64
}

func (b *budget) read(root *os.Root, subdir string) (map[string][]Part, error) {
	info, err := root.Lstat(subdir)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("expected a regular directory")
	}
	dir, err := root.OpenRoot(subdir)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	list, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer list.Close()
	if current, err := list.Stat(); err != nil || !os.SameFile(info, current) {
		return nil, fmt.Errorf("directory changed during inspection")
	}
	out := map[string][]Part{}
	for {
		entries, err := list.ReadDir(1)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		name := entries[0].Name()
		if !simpleName.MatchString(name) || strings.EqualFold(name, "go.mod") {
			return nil, fmt.Errorf("unsupported filename or nested Go module")
		}
		if b.files == 0 {
			return nil, fmt.Errorf("too many embedded files")
		}
		b.files--
		out[name], err = b.template(dir, name)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no matching files")
	}
	return out, nil
}

func (b *budget) template(dir *os.Root, name string) ([]Part, error) {
	info, err := dir.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular template file")
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if current, err := f.Stat(); err != nil || !os.SameFile(info, current) {
		return nil, fmt.Errorf("file changed during inspection")
	}
	data, err := io.ReadAll(io.LimitReader(f, b.bytes+1))
	if err != nil {
		return nil, err
	}
	b.bytes -= int64(len(data))
	if b.bytes < 0 {
		return nil, fmt.Errorf("embedded templates exceed 1 MiB")
	}
	return parts(data)
}
