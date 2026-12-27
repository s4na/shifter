// Package layers prepares local conversion reports and defers generation until review.
package layers

import (
	"fmt"
	"maps"
	"slices"

	"github.com/s4na/shifter/internal/app"
	"github.com/s4na/shifter/internal/layers/plan"
	"github.com/s4na/shifter/internal/layers/storage"
	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/railsresponses"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/views"
)

type Inspection = plan.Inspection

// ViewNames exposes only renderable templates from the same inspection.
func ViewNames(part Inspection) []string {
	r, _ := part.Report.(views.Report)
	return slices.Sorted(maps.Keys(r.Views))
}

func Inspect(layer, direction, input, table string) (Inspection, error) {
	switch layer {
	case "app":
		application, err := app.Inspect(direction, input)
		return plan.New(application, len(application.Endpoints), len(application.Issues), "ルートと HTTP の応答処理を生成しました。", func(partial bool) (map[string][]byte, error) {
			return app.Generate(direction, application, partial)
		}), err
	case "routes":
		var r routes.Report
		var err error
		if table != "" {
			r, err = routes.GoTable(input, table)
		} else {
			r, err = routes.Inspect(direction, input)
		}
		return plan.New(r, len(r.Routes), len(r.Issues), "ハンドラーの実装は含みません。", func(partial bool) (map[string][]byte, error) {
			return routes.Generate(direction, r, partial)
		}), err
	case "responses":
		const note = "個別の応答だけを移します。認可と分岐は呼び出し元で実装してください。"
		if direction == "to-go" {
			r, err := railsresponses.Inspect(input)
			return plan.New(r, len(r.Responses), len(r.Issues), note, func(partial bool) (map[string][]byte, error) {
				return railsresponses.Generate(r, partial)
			}), err
		}
		r, err := responses.Go(input)
		return plan.New(r, len(r.Responses), len(r.Issues), note, func(partial bool) (map[string][]byte, error) {
			return responses.Generate(r, partial)
		}), err
	case "views":
		r, err := views.Rails(input)
		return plan.New(r, len(r.Views), len(r.Issues), "JSON の組み立てだけを移します。データ取得、認可、キャッシュは含みません。", func(partial bool) (map[string][]byte, error) {
			return views.Generate(r, partial)
		}), err
	case "params":
		r, err := params.Rails(input)
		return plan.New(r, len(r.Filters), len(r.Issues), "JSON の入力項目を絞り込む処理だけを移します。認可や更新処理は含みません。", func(partial bool) (map[string][]byte, error) {
			return params.Generate(r, partial)
		}), err
	case "queries", "mutations", "records", "associations":
		return storage.Inspect(layer, direction, input)
	default:
		return Inspection{}, fmt.Errorf("unknown layer")
	}
}
