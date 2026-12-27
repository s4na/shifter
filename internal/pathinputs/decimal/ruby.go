// Package decimal shares Go's signed decimal parser across generated Ruby modules.
package decimal

import _ "embed"

// Ruby defines a private decimal method and its two error classes inside
// the enclosing module. The method returns the Go value and the parse error.
//
//go:embed parse.rb.txt
var Ruby string
