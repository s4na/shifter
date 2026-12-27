// Package calls supplies Ruby argument binding and case dispatch for generated Go.
package calls

import _ "embed"

//go:embed calls.go.txt
var Source []byte
