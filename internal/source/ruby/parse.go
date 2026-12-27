package ruby

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"
)

// Parse runs an embedded reader with exactly one JSON input and output.
// Keep JSON numbers intact even when an action body has type any.
func Parse[T any](name, reader string, input any) (T, error) {
	var zero T
	data, err := json.Marshal(input)
	if err != nil {
		return zero, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "-EUTF-8", "-e", reader)
	cmd.Dir = "/"
	cmd.Env = environment(cmd.Environ())
	cmd.Stdin = bytes.NewReader(data)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return zero, fmt.Errorf("%s: %w", name, ctx.Err())
	}
	if err != nil {
		return zero, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	dec.UseNumber()
	var result T
	if err := dec.Decode(&result); err != nil {
		return zero, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return zero, fmt.Errorf("%s: unexpected trailing output", name)
	}
	return result, nil
}

func environment(inherited []string) []string {
	env := []string{}
	for _, pair := range inherited {
		key, _, _ := strings.Cut(pair, "=")
		if key != "RUBYOPT" && key != "RUBYLIB" && key != "RUBYGEMS_GEMDEPS" && !strings.HasPrefix(key, "BUNDLE_") {
			env = append(env, pair)
		}
	}
	return env
}
