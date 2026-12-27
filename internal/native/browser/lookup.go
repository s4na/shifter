// Package browser discovers and emits native HTML views.
package browser

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/native/templates"
)

// View contains the generated declarations for a single controller action.
// Layout requires ApplicationController in the controller's ancestry.
type View struct {
	Code   string
	Layout bool
}

// Identifier keeps distinct Ruby bindings distinct even across namespaces.
func Identifier(binding string) string {
	return fmt.Sprintf("nativeView%x", binding)
}

const (
	viewRoot          = "app/views"
	applicationLayout = "app/views/layouts/application.html.erb"
)

var (
	bindingName  = regexp.MustCompile(`^[a-z][a-z0-9_]*(/[a-z][a-z0-9_]*)*#[a-z][a-zA-Z0-9_]*$`)
	errReadViews = errors.New("cannot safely read Rails views")
	errNoView    = errors.New("missing or ambiguous Rails view")
)

// Lookup supplies candidates for implicit renders. The controller compiler
// decides whether an action needs a view and rejects a missing candidate.
func Lookup(dir *os.Root, actions map[string]string) (map[string]View, error) {
	views := map[string]View{}
	if len(actions) == 0 {
		return views, nil
	}
	files, layouts, err := candidates(dir)
	if err != nil {
		return nil, err
	}

	var before, after string
	hasLayout := len(layouts) != 0
	if hasLayout {
		if len(layouts) != 1 || layouts[0] != applicationLayout {
			return views, nil
		}
		data, err := dir.ReadFile(applicationLayout)
		if err != nil {
			return nil, errReadViews
		}
		layout := strings.ReplaceAll(string(data), "\r\n", "\n")
		var found bool
		before, after, found = strings.Cut(layout, "<%= yield %>")
		if !found || !utf8.ValidString(layout) || strings.Contains(before, "<%") || strings.Contains(after, "<%") {
			return views, nil
		}
	}

	partials := map[string]string{}
	resolve := func(name string) (string, error) {
		if text, ok := partials[name]; ok {
			return text, nil
		}
		prefix, base := path.Split(name)
		text, err := files.read(dir, prefix+"_"+base)
		if err == nil {
			partials[name] = text
		}
		return text, err
	}
	for binding := range actions {
		if !bindingName.MatchString(binding) {
			continue
		}
		data, err := files.read(dir, strings.Replace(binding, "#", "/", 1))
		if errors.Is(err, errNoView) {
			continue
		}
		if err != nil {
			return nil, err
		}
		name := Identifier(binding)
		body := name
		if hasLayout {
			body += "_body"
		}
		code, err := templates.Compile(data, body, resolve)
		if errors.Is(err, errReadViews) {
			return nil, err
		}
		if err != nil {
			continue
		}
		if hasLayout {
			// Compile the body separately: layout text must never change the
			// trimming of control tags on the first and last template lines.
			code += fmt.Sprintf("func %s(c *frame) string { return %q + %s(c) + %q }\n", name, before, body, after)
		}
		views[binding] = View{Code: code, Layout: hasLayout}
	}
	return views, nil
}

type viewFiles map[string][]string

func (files viewFiles) read(dir *os.Root, stem string) (string, error) {
	paths := files[stem]
	if len(paths) != 1 || paths[0] != viewRoot+"/"+stem+".html.erb" {
		return "", errNoView
	}
	data, err := dir.ReadFile(paths[0])
	if err != nil {
		return "", errReadViews
	}
	return string(data), nil
}

// Account for all competing locales, formats, handlers and variants before
// reading any templates. Never follow a link to a file or directory.
func candidates(dir *os.Root) (viewFiles, []string, error) {
	files := viewFiles{}
	var layouts []string
	// Start at the app root to check both ancestors of every template by
	// their exact names, including on case-insensitive filesystems.
	err := fs.WalkDir(dir.FS(), ".", func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return errReadViews
		}
		if file == "." || file == "app" || file == viewRoot {
			if !entry.IsDir() {
				return errReadViews
			}
			return nil
		}
		relative, ok := strings.CutPrefix(file, viewRoot+"/")
		if !ok {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return errReadViews
		}
		if strings.HasPrefix(relative, "layouts/") {
			layouts = append(layouts, file)
			return nil
		}
		controller, name := path.Split(relative)
		if i := strings.IndexAny(name, ".+"); i >= 0 {
			name = name[:i]
		}
		stem := controller + name
		files[stem] = append(files[stem], file)
		return nil
	})
	return files, layouts, err
}
