// Package params translates individual Rails Strong Parameters filters.
package params

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"
)

type Report struct {
	Filters []Filter `json:"filters"`
	Issues  []Issue  `json:"issues"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

type Filter struct {
	Name   string  `json:"name"`
	File   string  `json:"file"`
	Line   int     `json:"line"`
	Method string  `json:"method"`
	Mode   string  `json:"mode"`
	Root   string  `json:"root,omitempty"`
	Fields []Field `json:"fields"`
}

type Field struct {
	Key    string  `json:"key"`
	Kind   string  `json:"kind"`
	Fields []Field `json:"fields,omitempty"`
}

//go:embed rails.rb
var parser string

// Rails reads controller source without requiring the application. Keep the
// Ruby process outside the input tree and discard project startup hooks.
func Rails(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	files := map[string]string{}
	for _, name := range []string{"app/controllers", "controller.rb"} {
		info, err := dir.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return Report{}, err
		}
		if (name == "controller.rb" && !info.Mode().IsRegular()) || (name == "app/controllers" && !info.IsDir()) {
			return Report{}, fmt.Errorf("unexpected source kind: %s", name)
		}
		err = fs.WalkDir(dir.FS(), name, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("unexpected symlink: %s", path)
			}
			if d.IsDir() || !strings.HasSuffix(path, ".rb") {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("expected regular file: %s", path)
			}
			b, err := dir.ReadFile(path)
			if err != nil {
				return err
			}
			if !utf8.Valid(b) || !utf8.ValidString(path) {
				return fmt.Errorf("expected UTF-8: %s", path)
			}
			files[path] = string(b)
			return nil
		})
		if err != nil {
			return Report{}, err
		}
	}
	if len(files) == 0 {
		return Report{}, fmt.Errorf("expected Ruby sources in app/controllers or controller.rb")
	}
	src, err := json.Marshal(files)
	if err != nil {
		return Report{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "-EUTF-8", "-e", parser)
	cmd.Dir = "/"
	for _, pair := range cmd.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if key != "RUBYOPT" && key != "RUBYLIB" && key != "RUBYGEMS_GEMDEPS" && !strings.HasPrefix(key, "BUNDLE_") {
			cmd.Env = append(cmd.Env, pair)
		}
	}
	cmd.Stdin = bytes.NewReader(src)
	var errout bytes.Buffer
	cmd.Stderr = &errout
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return Report{}, ctx.Err()
	}
	if err != nil {
		return Report{}, fmt.Errorf("Rails parameter analysis: %w: %s", err, strings.TrimSpace(errout.String()))
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return Report{}, err
	}
	return report, nil
}
