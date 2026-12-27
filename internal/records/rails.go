package records

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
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
