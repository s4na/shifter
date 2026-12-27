// Package input supplies request-scoped Rails parameter handling.
package input

import _ "embed"

//go:embed params.go.txt
var Source []byte
