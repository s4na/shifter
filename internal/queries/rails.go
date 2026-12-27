package queries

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

	"github.com/s4na/shifter/internal/records"
)

//go:embed rails.rb
var scopesParser string

// Rails parses model declarations without loading the application or a database.
func Rails(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	files := make(map[string]string)
	err = fs.WalkDir(dir.FS(), "app/models", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("unexpected symlink: %s", path)
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".rb") {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("expected a regular file: %s", path)
		}
		data, err := dir.ReadFile(path)
		if err != nil {
			return err
		}
		if !utf8.Valid(data) {
			return fmt.Errorf("expected UTF-8: %s", path)
		}
		files[path] = string(data)
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	columns, err := schemaTypes(dir)
	if err != nil {
		return Report{}, err
	}
	data, err := json.Marshal([]any{files, columns})
	if err != nil {
		return Report{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "-EUTF-8", "-e", scopesParser)
	cmd.Dir = "/"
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
		return Report{}, fmt.Errorf("Rails scope analysis: %w", ctx.Err())
	}
	if err != nil {
		return Report{}, fmt.Errorf("Rails scope analysis: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var report Report
	if err := json.Unmarshal(out, &report); err != nil {
		return Report{}, err
	}
	return report, nil
}

// Only a statically recognized schema can justify emitting a typed literal.
// Without a dump we can still compile ordering and caller-supplied binds.
func schemaTypes(dir *os.Root) (map[string]map[string]string, error) {
	columns := map[string]map[string]string{}
	const path = "db/schema.rb"
	info, err := dir.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return columns, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file: %s", path)
	}
	data, err := dir.ReadFile(path)
	if err != nil {
		return nil, err
	}
	schema, err := records.Rails(data)
	if err != nil {
		return nil, err
	}
	for _, table := range schema.Tables {
		kinds := map[string]string{}
		for _, col := range table.Columns {
			kinds[col.Name] = col.Kind
		}
		columns[table.Name] = kinds
	}
	return columns, nil
}
