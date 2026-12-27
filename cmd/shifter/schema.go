package main

import (
	"errors"
	"os"

	"github.com/s4na/shifter/internal/native"
	"github.com/s4na/shifter/internal/source/ruby"
)

// schemaCommand is independent of HTTP compilation. Its only output is a
// script for a new database. It does not connect to SQLite.
func schemaCommand(args []string) error {
	if len(args) != 3 || args[0] != "to-sqlite" {
		return errors.New("使い方: shifter schema to-sqlite 入力ディレクトリ 新規ディレクトリ")
	}
	dir, err := os.OpenRoot(args[1])
	if err != nil {
		return err
	}
	defer dir.Close()
	rules, err := ruby.Inflections(dir)
	if err != nil {
		return err
	}
	ddl, err := native.CompileSchema(dir, rules)
	if err != nil {
		return err
	}
	if len(ddl) == 0 {
		return errors.New("db/schema.rb がありません")
	}
	return writeFiles(args[2], map[string][]byte{"schema.sql": ddl})
}
