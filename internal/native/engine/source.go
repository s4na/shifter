// Package engine supplies the request-local class registry and HTTP lifecycle.
package engine

import (
	_ "embed"

	"github.com/s4na/shifter/internal/native/engine/input"
)

//go:embed dispatch.go.txt
var dispatch []byte

//go:embed web.go.txt
var web []byte

func Files() map[string][]byte {
	return map[string][]byte{"params.go": input.Source, "dispatch.go": dispatch, "web.go": web}
}
