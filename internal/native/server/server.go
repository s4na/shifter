// Package server assembles the runtime, database drivers and module metadata.
package server

import (
	_ "embed"
	"maps"

	"github.com/s4na/shifter/internal/native/engine"
	"github.com/s4na/shifter/internal/native/records"
	"github.com/s4na/shifter/internal/native/services"
	"github.com/s4na/shifter/internal/native/values"
)

//go:embed module.txt
var module []byte

//go:embed sums.txt
var sums []byte

//go:embed main.go.txt
var mainSource []byte

//go:embed mysql.go.txt
var mysql []byte

func Files() map[string][]byte {
	out := map[string][]byte{"go.mod": module, "go.sum": sums, "main.go": mainSource, "mysql.go": mysql}
	for _, module := range []map[string][]byte{engine.Files(), records.Files(), services.Files(), values.Files()} {
		maps.Copy(out, module)
	}
	return out
}
