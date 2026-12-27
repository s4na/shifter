package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/s4na/shifter/internal/project"
)

func projectCommand(args []string) error {
	flags := flag.NewFlagSet("project", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var opts project.Options
	flags.BoolVar(&opts.Production, "production", false, "select Rails production routes")
	flags.StringVar(&opts.SQLRoot, "sql-root", "", "Go SQL package")
	flags.StringVar(&opts.Schema, "schema", "", "SQLite schema file")
	flags.StringVar(&opts.Table, "table", "", "Go route table")
	partial := flags.Bool("partial", false, "allow unimplemented routes and incomplete parts")
	if err := flags.Parse(args); err != nil {
		return err
	}
	var invalid string
	flags.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			invalid = f.Name
		}
	})
	if invalid != "" {
		return fmt.Errorf("--%s の値を指定してください", invalid)
	}
	if flags.NArg() < 2 || flags.NArg() > 3 || *partial && flags.NArg() != 3 {
		return fmt.Errorf("使い方: shifter project [--production] [--partial] [--table 変数名] [--sql-root ディレクトリ] [--schema ファイル] (to-go | to-rails) 入力 [新規ディレクトリ]")
	}
	opts.Direction, opts.Root = flags.Arg(0), flags.Arg(1)
	p, err := project.Inspect(opts)
	if err != nil {
		return err
	}
	if flags.NArg() == 2 {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(p)
	}
	files, err := p.Generate(*partial)
	if err != nil {
		return err
	}
	if err := writeFiles(flags.Arg(2), files); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "ルート %d 件中、処理全体を変換したものは %d 件です。未実装の経路と各部の制約を shifter-project.json で確認してください。\n", len(p.Application.Routes), len(p.Application.Endpoints))
	return nil
}
