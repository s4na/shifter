package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/s4na/shifter"
	"github.com/s4na/shifter/internal/native"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "schema":
			return schemaCommand(args[1:])
		case "native":
			if len(args) > 1 && args[1] == "--audit" {
				return auditCommand(args[2:], os.Stdout)
			}
			production := len(args) > 1 && args[1] == "--production"
			if production {
				args = args[1:]
			}
			if len(args) != 4 {
				return fmt.Errorf("使い方: shifter native [--production] (to-go | to-rails) 入力ディレクトリ 新規ディレクトリ")
			}
			files, err := native.Generate(args[1], args[2], production)
			if err != nil {
				return err
			}
			return writeFiles(args[3], files)
		case "project":
			return projectCommand(args[1:])
		case "app", "views", "params", "associations", "routes", "records", "queries", "mutations", "responses":
			return convertLayer(args[0], args[1:])
		}
	}
	if len(args) == 3 && (args[0] == "to-rails" || args[0] == "to-go") {
		return convertAPI(args[0], args[1], args[2])
	}
	if len(args) != 2 || (args[0] != "to-ruby" && args[0] != "to-go") {
		return fmt.Errorf("使い方: shifter (to-ruby | to-go) 入力ファイル\n        shifter (to-rails | to-go) 入力ディレクトリ 新規ディレクトリ\n        shifter (app | routes | records | queries | responses) [--partial] (to-go | to-rails) 入力 [新規ディレクトリ]\n        shifter routes [--partial] --table 変数名 to-rails 入力 [新規ディレクトリ]\n        shifter (params | associations | views) [--partial] to-go 入力 [新規ディレクトリ]\n        shifter schema to-sqlite 入力ディレクトリ 新規ディレクトリ\n        shifter native [--production] (to-go | to-rails) 入力ディレクトリ 新規ディレクトリ\n        shifter native --audit [--production] (to-go | to-rails) 入力ディレクトリ\n        shifter project [オプション] (to-go | to-rails) 入力 [新規ディレクトリ]\n        shifter mutations [--partial] to-rails 入力 [新規ディレクトリ]")
	}
	source, err := os.ReadFile(args[1])
	if err != nil {
		return err
	}
	convert := shifter.ToRuby
	if args[0] == "to-go" {
		convert = shifter.ToGo
	}
	code, err := convert(source)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(code)
	return err
}

func convertAPI(direction, input, output string) error {
	read := func(name string) ([]byte, error) {
		return os.ReadFile(filepath.Join(input, name))
	}
	var files map[string][]byte
	if direction == "to-rails" {
		source, err := read("main.go")
		if err != nil {
			return err
		}
		files, err = shifter.ToRails(source)
		if err != nil {
			return err
		}
	} else {
		routes, err := read("config/routes.rb")
		if err != nil {
			return err
		}
		controller, err := read("app/controllers/numbers_controller.rb")
		if err != nil {
			return err
		}
		code, err := shifter.FromRails(routes, controller)
		if err != nil {
			return err
		}
		files = map[string][]byte{"main.go": code}
	}
	return writeFiles(output, files)
}

func writeFiles(output string, files map[string][]byte) error {
	if err := os.Mkdir(output, 0700); err != nil {
		return err
	}
	for name, data := range files {
		path := filepath.Join(output, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			return err
		}
	}
	return nil
}
