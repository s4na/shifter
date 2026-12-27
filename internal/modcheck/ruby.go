package modcheck

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"
)

//go:embed measure.rb
var measureRuby string

type rubyUnit struct {
	File    string
	Name    string
	Lines   int
	Imports []string
	Methods map[string]int
	Edges   [][2]string
}

func (a *analysis) analyzeRuby(files map[string]string) error {
	if len(files) == 0 {
		return nil
	}
	input, err := json.Marshal(files)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ruby", "-EUTF-8", "-e", measureRuby)
	cmd.Dir = "/"
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME")}
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("Ruby analysis: %w: %s", err, stderr.String())
	}
	var units []rubyUnit
	if err := json.Unmarshal(out, &units); err != nil {
		return err
	}
	for _, unit := range units {
		id := unit.File + ":" + unit.Name
		g := a.module(id, unit.File, unit.Lines)
		for _, imp := range unit.Imports {
			a.imports.connect(id, imp)
		}
		for name, lines := range unit.Methods {
			a.Functions[id+"#"+name] = lines
			g.add(name)
		}
		for _, edge := range unit.Edges {
			g.connect(edge[0], edge[1])
			g.connect(edge[1], edge[0])
		}
	}
	return nil
}
