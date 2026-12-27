// Package railsparse passes local Ruby sources as data to trusted syntax readers.
package railsparse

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

//go:embed syntax.rb
var syntax string

// WithSyntax shares the literal and HTTP status grammar between analyzers.
// Pass embedded Ruby programs only.
func WithSyntax(programs ...string) string {
	return syntax + "\n" + strings.Join(programs, "\n")
}

// Controllers scans ordinary controller directories and single-file examples.
func Controllers[T any](root, label, program string) (T, error) {
	var zero T
	dir, err := os.OpenRoot(root)
	if err != nil {
		return zero, err
	}
	defer dir.Close()
	files, err := Files(dir, nil, "app/controllers", "controller.rb")
	if err != nil {
		return zero, err
	}
	if len(files) == 0 {
		return zero, fmt.Errorf("expected Ruby sources in app/controllers or controller.rb")
	}
	return Analyze[T](label, program, files)
}

// Analyze runs an embedded reader outside the input directory. No user
// source or filename may be part of the program or the Ruby load path.
func Analyze[T any](label, program string, input any) (T, error) {
	var zero T
	data, err := json.Marshal(input)
	if err != nil {
		return zero, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "-EUTF-8", "-e", program)
	cmd.Dir = "/"
	// Drop Ruby and Bundler startup hooks, even in a checkout with a Gemfile.
	for _, pair := range cmd.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if key != "RUBYOPT" && key != "RUBYLIB" && key != "RUBYGEMS_GEMDEPS" && !strings.HasPrefix(key, "BUNDLE_") {
			cmd.Env = append(cmd.Env, pair)
		}
	}
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return zero, fmt.Errorf("%s: %w", label, ctx.Err())
	}
	if err != nil {
		return zero, fmt.Errorf("%s: %w: %s", label, err, strings.TrimSpace(stderr.String()))
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	var result T
	if err := dec.Decode(&result); err != nil {
		return zero, err
	}
	return result, nil
}

// Files reads only regular Ruby files. Skip previously read sources when
// checking additional directories for application overrides.
func Files(dir *os.Root, known map[string]string, paths ...string) (map[string]string, error) {
	files := map[string]string{}
	for _, path := range paths {
		info, err := dir.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if (path == "controller.rb") != info.Mode().IsRegular() || path != "controller.rb" && !info.IsDir() {
			return nil, fmt.Errorf("unexpected Rails source kind: %s", path)
		}
		err = fs.WalkDir(dir.FS(), path, func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("unexpected symlink: %s", name)
			}
			if d.IsDir() || !strings.HasSuffix(name, ".rb") {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("expected a regular Ruby file: %s", name)
			}
			if _, ok := known[name]; ok {
				return nil
			}
			src, err := dir.ReadFile(name)
			if err != nil {
				return err
			}
			if !utf8.Valid(src) || !utf8.ValidString(name) {
				return fmt.Errorf("expected UTF-8: %s", name)
			}
			files[name] = string(src)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}
