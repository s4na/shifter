// Package values provides Ruby value operations for generated Go programs.
package values

import (
	_ "embed"

	"github.com/s4na/shifter/internal/native/values/collections"
)

//go:embed values.go.txt
var scalars string

//go:embed json.go.txt
var codec string

func Files() map[string][]byte {
	return map[string][]byte{
		"values.go":             []byte(scalars),
		"values_collections.go": collections.Source(),
		"values_json.go":        []byte(codec),
	}
}
