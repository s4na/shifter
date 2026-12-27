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
)

// Lookup supplies candidates for implicit renders. The controller compiler
// decides whether an action needs a view and rejects a missing candidate.
func Lookup(dir *os.Root, actions map[string]string) (map[string]View, error) {
	views := map[string]View{}
	if len(actions) == 0 {
		return views, nil
	}
	files, layouts, err := candidates(dir, actions)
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

	for binding, paths := range files {
		if len(paths) != 1 || !bindingName.MatchString(binding) {
			continue
		}
		controller, action, _ := strings.Cut(binding, "#")
		if paths[0] != viewRoot+"/"+controller+"/"+action+".html.erb" {
			continue
		}
		data, err := dir.ReadFile(paths[0])
		if err != nil {
			return nil, errReadViews
		}
		name := Identifier(binding)
		body := name
		if hasLayout {
			body += "_body"
		}
		code, err := templates.Compile(string(data), body)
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

// Account for all competing locales, formats, handlers and variants before
// reading any templates. Never follow a link to a file or directory.
func candidates(dir *os.Root, actions map[string]string) (map[string][]string, []string, error) {
	files := map[string][]string{}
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
		binding := strings.TrimSuffix(controller, "/") + "#" + name
		if _, ok := actions[binding]; ok {
			files[binding] = append(files[binding], file)
		}
		return nil
	})
	return files, layouts, err
}
