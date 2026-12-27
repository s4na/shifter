package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/s4na/shifter/internal/app"
	"github.com/s4na/shifter/internal/associations"
	"github.com/s4na/shifter/internal/mutations"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
)

type inspection struct {
	report        any
	count, issues int
	note          string
	generate      func(bool) (map[string][]byte, error)
}

func inspect(layer, direction, input, table string) (inspection, error) {
	switch layer {
	case "app":
		plan, err := app.Inspect(direction, input)
		return inspection{plan, len(plan.Endpoints), len(plan.Issues), "ルートと HTTP の応答処理を生成しました。", func(partial bool) (map[string][]byte, error) {
			return app.Generate(direction, plan, partial)
		}}, err
	case "routes":
		var r routes.Report
		var err error
		if table != "" {
			r, err = routes.GoTable(input, table)
		} else {
			r, err = routes.Inspect(direction, input)
		}
		return inspection{r, len(r.Routes), len(r.Issues), "ハンドラーの実装は含みません。", func(partial bool) (map[string][]byte, error) {
			return routes.Generate(direction, r, partial)
		}}, err
	case "mutations":
		r, err := mutations.Go(input)
		return inspection{r, len(r.Mutations), len(r.Issues), "書き込みは実行していません。認可とトランザクションは呼び出し元で管理してください。", func(partial bool) (map[string][]byte, error) {
			return mutations.Generate(r, partial)
		}}, err
	case "associations":
		r, err := associations.Rails(input)
		return inspection{r, len(r.Associations), len(r.Issues), "関連先の読み取りだけを移します。認可や更新処理は含みません。", func(partial bool) (map[string][]byte, error) {
			return associations.Generate(r, partial)
		}}, err
	case "params":
		r, err := params.Rails(input)
		return inspection{r, len(r.Filters), len(r.Issues), "JSON の入力項目を絞り込む処理だけを移します。認可や更新処理は含みません。", func(partial bool) (map[string][]byte, error) {
			return params.Generate(r, partial)
		}}, err
	case "queries":
		var r queries.Report
		var err error
		if direction == "to-go" {
			r, err = queries.Rails(input)
		} else {
			r, err = queries.Go(input)
		}
		return inspection{r, len(r.Queries), len(r.Issues), "検索式だけを移します。認証や呼び出し元の条件は含みません。", func(partial bool) (map[string][]byte, error) {
			return queries.Generate(direction, r, partial)
		}}, err
	case "records":
		info, err := os.Stat(input)
		if err != nil {
			return inspection{}, err
		}
		if !info.Mode().IsRegular() {
			return inspection{}, fmt.Errorf("スキーマファイルを指定してください")
		}
		src, err := os.ReadFile(input)
		if err != nil {
			return inspection{}, err
		}
		var r records.Report
		if direction == "to-go" {
			r, err = records.Rails(src)
		} else {
			r, err = records.SQLite(src)
		}
		return inspection{r, len(r.Tables), len(r.Issues), "既存のテーブルを読み取るためのコードです。", func(partial bool) (map[string][]byte, error) {
			return records.Generate(direction, r, partial)
		}}, err
	default:
		return inspection{}, fmt.Errorf("unknown layer")
	}
}

func convertLayer(layer string, args []string) error {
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
	only := map[string]string{"mutations": "to-rails", "params": "to-go", "associations": "to-go"}[layer]
	directions := only
	if directions == "" {
		directions = "(to-go | to-rails)"
	}
	if len(args) < 2 || len(args) > 3 || partial && len(args) != 3 ||
		args[0] != "to-rails" && args[0] != "to-go" || only != "" && args[0] != only {
		return fmt.Errorf("使い方: shifter %s [--partial] %s 入力 [新規ディレクトリ]", layer, directions)
	}
	result, err := inspect(layer, args[0], args[1], table)
	if err != nil {
		return err
	}
	if len(args) == 2 {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result.report)
	}
	files, err := result.generate(partial)
	if err != nil {
		return err
	}
	if err := writeFiles(args[2], files); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%s %d 件、要確認 %d 件。%s\n", layer, result.count, result.issues, result.note)
	return nil
}
