// Package program supplies the generated method registry and Go library calls.
package program

import (
	_ "embed"

	"github.com/s4na/shifter/internal/gorails/stdlib"
	"github.com/s4na/shifter/internal/gorails/values"
)

//go:embed dispatch.rb
var dispatch []byte

//go:embed functions.rb
var functions []byte

func Files() map[string][]byte {
	return map[string][]byte{"dispatch.rb": dispatch, "functions.rb": functions}
}

// Runtime provides the generated support files in dependency order.
func Runtime() []map[string][]byte {
	return []map[string][]byte{values.Files(), stdlib.Files(), Files()}
}
