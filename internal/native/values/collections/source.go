// Package collections supplies Ruby array and hash operations to the Go host.
package collections

import _ "embed"

//go:embed collections.go.txt
var source string

// Source returns a fresh copy of the collection operations.
func Source() []byte { return []byte(source) }
