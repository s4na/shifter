// Package program supplies the generated method registry and Go library calls.
package program

import _ "embed"

//go:embed dispatch.rb
var dispatch []byte

//go:embed functions.rb
var functions []byte

func Files() map[string][]byte {
	return map[string][]byte{"dispatch.rb": dispatch, "functions.rb": functions}
}
