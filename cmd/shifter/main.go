package main

import (
	"fmt"
	"os"

	"github.com/s4na/shifter"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 || (args[0] != "to-ruby" && args[0] != "to-go") {
		return fmt.Errorf("使い方: shifter (to-ruby | to-go) 入力ファイル")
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
