package railsinput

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

	"github.com/s4na/shifter/internal/app/endpoint"
)

// Only these trusted sources form the program. Files from the application
// travel as JSON on stdin, never through the Ruby load path.
//
//go:embed syntax.rb
var syntax string

//go:embed declarations.rb
var declarations string

//go:embed relation.rb
var relation string

//go:embed record_write.rb
var recordWrite string

//go:embed health.rb
var health string

//go:embed actions.rb
var actions string

var railsActions = strings.Join([]string{syntax, declarations, relation, recordWrite, health, actions}, "\n")

// readActions passes source text and the reports to the analyzer. No application
// filenames are used as require paths and no application code is evaluated.
func readActions(root string, input inputs) (endpoint.Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return endpoint.Report{}, err
	}
	defer dir.Close()
	// controller.rb covers single-file, non-autoloaded APIs.
	files, err := rubyFiles(dir, nil, "controller.rb", "app/controllers", "app/models")
	if err != nil {
		return endpoint.Report{}, err
	}
	check, err := healthInputs(dir, input.Routes.Routes, files)
	if err != nil {
		return endpoint.Report{}, err
	}
	data, err := json.Marshal([]any{input, files, check})
	if err != nil {
		return endpoint.Report{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "-EUTF-8", "-e", railsActions)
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
		return endpoint.Report{}, fmt.Errorf("Rails action analysis: %w", ctx.Err())
	}
	if err != nil {
		return endpoint.Report{}, fmt.Errorf("Rails action analysis: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	var result endpoint.Report
	if err := dec.Decode(&result); err != nil {
		return endpoint.Report{}, err
	}
	return result, nil
}

// Only regular Ruby files are sent to the local syntax reader.
func rubyFiles(dir *os.Root, known map[string]string, paths ...string) (map[string]string, error) {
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
			if !utf8.Valid(src) {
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
