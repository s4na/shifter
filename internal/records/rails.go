package records

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

//go:embed rails.rb
var schemaParser string

// Rails reads a schema dump without loading Active Record or the application.
func Rails(source []byte) (Report, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "--disable-gems", "-EUTF-8", "-e", schemaParser)
	// Use bundled Prism and JSON only. Ignore Ruby and Bundler startup hooks.
	cmd.Dir = "/"
	cmd.Env = []string{}
	cmd.Stdin = bytes.NewReader(source)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if ctx.Err() != nil {
		return Report{}, fmt.Errorf("Rails schema analysis: %w", ctx.Err())
	}
	if err != nil {
		return Report{}, fmt.Errorf("Rails schema analysis: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return Report{}, err
	}
	return report, nil
}

// Query the installed version once. No input schema, application path or
// Ruby startup hooks are passed to the interpreter.
var reservedAttributes = sync.OnceValues(func() (map[string]bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "-ractive_record", "-e", `base = ActiveRecord::Base
puts ActiveRecord::AttributeMethods.dangerous_attribute_methods.select { |name| base.dangerous_attribute_method?(name) }`)
	cmd.Dir = "/"
	for _, pair := range cmd.Environ() {
		key, _, _ := strings.Cut(pair, "=")
		if key != "RUBYOPT" && key != "RUBYLIB" && key != "RUBYGEMS_GEMDEPS" && !strings.HasPrefix(key, "BUNDLE_") {
			cmd.Env = append(cmd.Env, pair)
		}
	}
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("cannot check reserved attributes with Active Record: %w", err)
	}
	names := map[string]bool{}
	for _, name := range strings.Fields(string(data)) {
		names[name] = true
	}
	if !names["save"] {
		return nil, fmt.Errorf("invalid Active Record reserved attribute list")
	}
	return names, nil
})
