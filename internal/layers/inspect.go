// Package layers prepares local conversion reports and defers generation until review.
package layers

import (
	"fmt"
	"os"

	"github.com/s4na/shifter/internal/app"
	"github.com/s4na/shifter/internal/associations"
	"github.com/s4na/shifter/internal/mutations"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes"
)

type Inspection struct {
	Report        any
	Count, Issues int
	Note          string
	Generate      func(bool) (map[string][]byte, error)
}

func Inspect(layer, direction, input, table string) (Inspection, error) {
	switch layer {
	case "app":
		plan, err := app.Inspect(direction, input)
		return Inspection{plan, len(plan.Endpoints), len(plan.Issues), "ルートと HTTP の応答処理を生成しました。", func(partial bool) (map[string][]byte, error) {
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
		return Inspection{r, len(r.Routes), len(r.Issues), "ハンドラーの実装は含みません。", func(partial bool) (map[string][]byte, error) {
			return routes.Generate(direction, r, partial)
		}}, err
	case "responses":
		const note = "個別の応答だけを移します。認可と分岐は呼び出し元で実装してください。"
		if direction == "to-go" {
			r, err := responses.Rails(input)
			return Inspection{r, len(r.Responses), len(r.Issues), note, func(partial bool) (map[string][]byte, error) {
				return responses.GenerateGo(r, partial)
			}}, err
		}
		r, err := responses.Go(input)
		return Inspection{r, len(r.Responses), len(r.Issues), note, func(partial bool) (map[string][]byte, error) {
			return responses.Generate(r, partial)
		}}, err
	case "mutations":
		r, err := mutations.Go(input)
		return Inspection{r, len(r.Mutations), len(r.Issues), "書き込みは実行していません。認可とトランザクションは呼び出し元で管理してください。", func(partial bool) (map[string][]byte, error) {
			return mutations.Generate(r, partial)
		}}, err
	case "associations":
		r, err := associations.Rails(input)
		return Inspection{r, len(r.Associations), len(r.Issues), "関連先の読み取りだけを移します。認可や更新処理は含みません。", func(partial bool) (map[string][]byte, error) {
			return associations.Generate(r, partial)
		}}, err
	case "params":
		r, err := params.Rails(input)
		return Inspection{r, len(r.Filters), len(r.Issues), "JSON の入力項目を絞り込む処理だけを移します。認可や更新処理は含みません。", func(partial bool) (map[string][]byte, error) {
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
		return Inspection{r, len(r.Queries), len(r.Issues), "検索式だけを移します。認証や呼び出し元の条件は含みません。", func(partial bool) (map[string][]byte, error) {
			return queries.Generate(direction, r, partial)
		}}, err
	case "records":
		info, err := os.Lstat(input)
		if err != nil {
			return Inspection{}, err
		}
		if !info.Mode().IsRegular() {
			return Inspection{}, fmt.Errorf("スキーマファイルを指定してください")
		}
		src, err := os.ReadFile(input)
		if err != nil {
			return Inspection{}, err
		}
		return Records(direction, src)
	default:
		return Inspection{}, fmt.Errorf("unknown layer")
	}
}

func Records(direction string, src []byte) (Inspection, error) {
	var err error
	var r records.Report
	if direction == "to-go" {
		r, err = records.Rails(src)
	} else {
		r, err = records.SQLite(src)
	}
	return Inspection{r, len(r.Tables), len(r.Issues), "既存のテーブルを読み取るためのコードです。", func(partial bool) (map[string][]byte, error) {
		return records.Generate(direction, r, partial)
	}}, err
}
