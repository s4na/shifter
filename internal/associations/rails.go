// Package associations extracts single-hop reads of persisted records.
package associations

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/records"
)

type Report struct {
	Associations []Association `json:"associations"`
	Issues       []Issue       `json:"issues"`
}

type Issue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

// The caller binds the persisted value of OwnerKey, which is usually a
// foreign key on belongs_to and the owner's primary key on has_many/has_one.
type Association struct {
	Name        string   `json:"name"`
	File        string   `json:"file"`
	Line        int      `json:"line"`
	Kind        string   `json:"kind"`
	OwnerTable  string   `json:"owner_table"`
	OwnerKey    string   `json:"owner_key"`
	KeyType     string   `json:"key_type"`
	TargetTable string   `json:"target_table"`
	TargetKey   string   `json:"target_key"`
	SQL         string   `json:"sql"`
	Omitted     []string `json:"omitted,omitempty"`
}

//go:embed rails.rb
var parser string

// Rails reads the application's declarations and schema without running them.
func Rails(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	const schemaFile = "db/schema.rb"
	info, err := dir.Lstat(schemaFile)
	if err != nil {
		return Report{}, err
	}
	if !info.Mode().IsRegular() {
		return Report{}, fmt.Errorf("expected regular file: %s", schemaFile)
	}
	data, err := dir.ReadFile(schemaFile)
	if err != nil {
		return Report{}, err
	}
	schema, err := records.Rails(data)
	if err != nil {
		return Report{}, err
	}
	files := map[string]string{}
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
			return fmt.Errorf("expected regular file: %s", path)
		}
		src, err := dir.ReadFile(path)
		if err != nil {
			return err
		}
		if !utf8.Valid(src) || !utf8.ValidString(path) {
			return fmt.Errorf("expected UTF-8: %s", path)
		}
		files[path] = string(src)
		return nil
	})
	if err != nil {
		return Report{}, err
	}
	report, err := inspect(files, schema.Tables)
	if err != nil {
		return Report{}, err
	}
	for _, issue := range schema.Issues {
		report.Issues = append(report.Issues, Issue{schemaFile, issue.Line, issue.Reason})
	}
	return report, nil
}

func inspect(files map[string]string, tables []records.Table) (Report, error) {
	data, err := json.Marshal([]any{files, tables})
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
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return Report{}, fmt.Errorf("association analysis: %w", ctx.Err())
	}
	if err != nil {
		return Report{}, fmt.Errorf("association analysis: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var report Report
	if err := json.Unmarshal(out, &report); err != nil {
		return Report{}, err
	}
	return report, nil
}
