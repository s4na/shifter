package routes

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

//go:embed rails.rb
var railsScript string

// Rails expands literal declarations with the installed Action Pack. The parser
// receives source bytes, never an application path or an executable Ruby file.
func Rails(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	const file = "config/routes.rb"
	info, err := dir.Stat(file)
	if err != nil {
		return Report{}, err
	}
	if !info.Mode().IsRegular() {
		return Report{}, fmt.Errorf("%s is not a regular file", file)
	}
	source, err := dir.ReadFile(file)
	if err != nil {
		return Report{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "-e", railsScript)
	cmd.Dir = "/"
	// Do not auto-load the inspected application's Gemfile or initializer.
	for _, pair := range cmd.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if key != "RUBYOPT" && key != "RUBYLIB" && key != "RUBYGEMS_GEMDEPS" && !strings.HasPrefix(key, "BUNDLE_") {
			cmd.Env = append(cmd.Env, pair)
		}
	}
	cmd.Stdin = bytes.NewReader(source)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return Report{}, fmt.Errorf("Rails route analysis: %w", ctx.Err())
	}
	if err != nil {
		return Report{}, fmt.Errorf("Rails route analysis: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var result Report
	if err := json.Unmarshal(data, &result); err != nil {
		return Report{}, err
	}
	return result, nil
}
