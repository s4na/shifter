package main

import (
	"encoding/json"
	"errors"
	"io"

	"github.com/s4na/shifter/internal/native"
	"github.com/s4na/shifter/internal/native/inspection"
)

func nativeCommand(args []string, out io.Writer) error {
	audit := len(args) > 0 && args[0] == "--audit"
	if audit {
		args = args[1:]
	}
	rejectSkipped := audit && len(args) > 0 && args[0] == "--reject-skipped"
	if rejectSkipped {
		args = args[1:]
	}
	production := len(args) > 0 && args[0] == "--production"
	entry := ""
	if production {
		args = args[1:]
	} else if len(args) > 0 && args[0] == "--package" {
		if len(args) < 2 || args[1] == "" {
			return errors.New("--package には Go モジュール内の相対パスが必要です")
		}
		entry = args[1]
		args = args[2:]
	}
	if audit && len(args) != 2 || !audit && len(args) != 3 {
		return errors.New("使い方: shifter native [--audit [--reject-skipped]] [--production | --package パス] (to-go | to-rails) 入力ディレクトリ [新規ディレクトリ]")
	}
	if rejectSkipped && args[0] != "to-go" {
		return errors.New("--reject-skipped は Rails 入力の診断に使います")
	}
	in, err := native.Open(args[0], args[1], production, entry)
	if err != nil {
		return err
	}
	if !audit {
		files, err := in.Generate()
		if err != nil {
			return err
		}
		return writeFiles(args[2], files)
	}
	report, err := inspection.InspectInput(in)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(out).Encode(report); err != nil {
		return err
	}
	if report.Result != "generated" {
		return errors.New("変換できない処理があります。診断結果を確認してください")
	}
	if rejectSkipped && !report.NoSkippedClasses() {
		return errors.New("HTTP サーバーへの変換対象外のクラスがあるか、クラスの検査が完了していません")
	}
	return nil
}
