package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/s4na/shifter/internal/routes"
)

func convertRoutes(args []string) error {
	partial := len(args) > 0 && args[0] == "--partial"
	if partial {
		args = args[1:]
	}
	if len(args) < 2 || len(args) > 3 || partial && len(args) != 3 {
		return fmt.Errorf("使い方: shifter routes [--partial] (to-go | to-rails) 入力ディレクトリ [新規ディレクトリ]")
	}
	report, err := routes.Inspect(args[0], args[1])
	if err != nil {
		return err
	}
	if len(args) == 2 {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(report)
	}
	files, err := routes.Generate(args[0], report, partial)
	if err != nil {
		return err
	}
	if err := writeFiles(args[2], files); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "ルート %d 件、要確認 %d 件。ハンドラーの実装は含みません。\n", len(report.Routes), len(report.Issues))
	return nil
}
