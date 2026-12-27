package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/s4na/shifter/internal/layers"
)

func convertLayer(layer string, args []string) error {
	production := len(args) > 0 && args[0] == "--production"
	if production {
		args = args[1:]
	}
	partial := len(args) > 0 && args[0] == "--partial"
	if partial {
		args = args[1:]
	}
	table := ""
	if layer == "routes" && len(args) > 0 && args[0] == "--table" {
		if len(args) < 2 || args[1] == "" {
			return fmt.Errorf("ルート表の変数名を指定してください")
		}
		table, args = args[1], args[2:]
		if !partial && len(args) > 0 && args[0] == "--partial" {
			partial, args = true, args[1:]
		}
		if len(args) < 2 || args[0] != "to-rails" {
			return fmt.Errorf("使い方: shifter routes [--partial] --table 変数名 to-rails 入力 [新規ディレクトリ]")
		}
	}
	only := map[string]string{"views": "to-go", "mutations": "to-rails", "params": "to-go", "associations": "to-go"}[layer]
	directions := only
	if directions == "" {
		directions = "(to-go | to-rails)"
	}
	if len(args) < 2 || len(args) > 3 || partial && len(args) != 3 ||
		args[0] != "to-rails" && args[0] != "to-go" || only != "" && args[0] != only {
		return fmt.Errorf("使い方: shifter %s [--partial] %s 入力 [新規ディレクトリ]", layer, directions)
	}
	result, err := layers.Inspect(layer, args[0], args[1], table, production)
	if err != nil {
		return err
	}
	if len(args) == 2 {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result.Report)
	}
	files, err := result.Generate(partial)
	if err != nil {
		return err
	}
	if err := writeFiles(args[2], files); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%s %d 件、要確認 %d 件。%s\n", layer, result.Count, result.Issues, result.Note)
	return nil
}
