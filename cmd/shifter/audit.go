package main

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/s4na/shifter/internal/native/inspection"
)

func auditCommand(args []string, out io.Writer) error {
	production := len(args) > 0 && args[0] == "--production"
	if production {
		args = args[1:]
	}
	if len(args) != 2 {
		return errors.New("使い方: shifter native --audit [--production] (to-go | to-rails) 入力ディレクトリ")
	}
	report, err := inspection.Inspect(args[0], args[1], production)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if report.Result != "generated" {
		return errors.New("変換できない処理があります。診断結果を確認してください")
	}
	return nil
}
