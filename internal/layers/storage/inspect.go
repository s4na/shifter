// Package storage inspects schemas and database operations for standalone
// conversions and libraries embedded in a project.
package storage

import (
	"fmt"
	"os"

	"github.com/s4na/shifter/internal/associations"
	"github.com/s4na/shifter/internal/layers/plan"
	"github.com/s4na/shifter/internal/mutations"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
)

func Inspect(layer, direction, input string) (plan.Inspection, error) {
	switch layer {
	case "mutations":
		r, err := mutations.Go(input)
		return plan.New(r, len(r.Mutations), len(r.Issues), "書き込みは実行していません。認可とトランザクションは呼び出し元で管理してください。", func(partial bool) (map[string][]byte, error) {
			return mutations.Generate(r, partial)
		}), err
	case "associations":
		r, err := associations.Rails(input)
		return plan.New(r, len(r.Associations), len(r.Issues), "関連先の読み取りだけを移します。認可や更新処理は含みません。", func(partial bool) (map[string][]byte, error) {
			return associations.Generate(r, partial)
		}), err
	case "queries":
		var r queries.Report
		var err error
		if direction == "to-go" {
			r, err = queries.Rails(input)
		} else {
			r, err = queries.Go(input)
		}
		return plan.New(r, len(r.Queries), len(r.Issues), "検索式だけを移します。認証や呼び出し元の条件は含みません。", func(partial bool) (map[string][]byte, error) {
			return queries.Generate(direction, r, partial)
		}), err
	case "records":
		info, err := os.Lstat(input)
		if err != nil {
			return plan.Inspection{}, err
		}
		if !info.Mode().IsRegular() {
			return plan.Inspection{}, fmt.Errorf("スキーマファイルを指定してください")
		}
		src, err := os.ReadFile(input)
		if err != nil {
			return plan.Inspection{}, err
		}
		return Records(direction, src)
	default:
		return plan.Inspection{}, fmt.Errorf("unknown layer")
	}
}

func Records(direction string, src []byte) (plan.Inspection, error) {
	var err error
	var r records.Report
	if direction == "to-go" {
		r, err = records.Rails(src)
	} else {
		r, err = records.SQLite(src)
	}
	return plan.New(r, len(r.Tables), len(r.Issues), "既存のテーブルを読み取るためのコードです。", func(partial bool) (map[string][]byte, error) {
		return records.Generate(direction, r, partial)
	}), err
}
