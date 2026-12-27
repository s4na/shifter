package modcheck

import (
	"fmt"
	"go/ast"
	"io/fs"
	"maps"
	"path"
	"strconv"
	"strings"
	"unicode"
)

// Only search measured files in the supplied revision. The working tree may
// differ from the revision under comparison, even for the same embed pattern.
func (a *analysis) collectEmbedded(dir string, file *ast.File) error {
	// A blank line may separate the directive from the variable declaration.
	for _, comments := range file.Comments {
		for _, comment := range comments.List {
			rest, found := strings.CutPrefix(comment.Text, "//go:embed")
			if !found || rest == "" || (rest[0] != ' ' && rest[0] != '\t') {
				continue
			}
			if err := a.matchEmbedded(dir, rest); err != nil {
				return err
			}
		}
	}
	return nil
}

func (a *analysis) matchEmbedded(dir, rest string) error {
	prefix := dir + "/"
	if dir == "." {
		prefix = ""
	}
	for rest = strings.TrimSpace(rest); rest != ""; rest = strings.TrimSpace(rest) {
		pattern := rest
		if rest[0] == '"' || rest[0] == '`' {
			token, err := strconv.QuotedPrefix(rest)
			if err != nil {
				return err
			}
			pattern, err = strconv.Unquote(token)
			if err != nil {
				return err
			}
			rest = rest[len(token):]
			if rest != "" && strings.IndexFunc(rest, unicode.IsSpace) != 0 {
				return fmt.Errorf("missing space between embedded paths")
			}
		} else if i := strings.IndexFunc(rest, unicode.IsSpace); i >= 0 {
			pattern, rest = rest[:i], rest[i:]
		} else {
			rest = ""
		}
		pattern, all := strings.CutPrefix(pattern, "all:")
		if _, err := path.Match(pattern, ""); err != nil || !fs.ValidPath(pattern) || pattern == "." {
			return fmt.Errorf("invalid embed pattern %q", pattern)
		}
		for file := range a.Files {
			relative, inside := strings.CutPrefix(file, prefix)
			if inside && fs.ValidPath(relative) && matchesSource(pattern, relative, all) && !a.crossesModule(dir, file) {
				if a.embedded[dir] == nil {
					a.embedded[dir] = names{}
				}
				a.embedded[dir][file] = true
			}
		}
	}
	return nil
}

// Go cannot embed files from a nested module. Keep its own measurement
// independent, including sources that its packages embed themselves.
func (a *analysis) crossesModule(dir, file string) bool {
	for current := path.Dir(file); current != dir && current != "."; current = path.Dir(current) {
		if a.moduleRoots[current] {
			return true
		}
	}
	return false
}

// A matching directory also includes descendants, except implicit hidden
// files and directories unless the pattern explicitly opts in with all:.
func matchesSource(pattern, file string, all bool) bool {
	for file != "." {
		if matched, _ := path.Match(pattern, file); matched {
			return true
		}
		base := path.Base(file)
		if !all && (base[0] == '.' || base[0] == '_') {
			return false
		}
		file = path.Dir(file)
	}
	return false
}

func (a *analysis) addEmbedded(m *Module) {
	m.WithEmbedded = m.Lines
	extra := maps.Clone(a.embedded[m.Name])
	for file := range a.sources[m.Name] {
		delete(extra, file)
	}
	m.Embedded = extra.sorted()
	for _, name := range m.Embedded {
		m.WithEmbedded += a.Files[name]
	}
}
