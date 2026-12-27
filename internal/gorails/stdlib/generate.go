// Package stdlib provides runtime adapters for translated Go package calls.
package stdlib

import (
	"bytes"
	_ "embed"
	"maps"

	"github.com/s4na/shifter/internal/gorails/stdlib/database"
	"github.com/s4na/shifter/internal/gorails/stdlib/network"
)

//go:embed adapters.rb
var adapters []byte

//go:embed integers.rb
var integers []byte

//go:embed logging.rb
var logging []byte

//go:embed reference.rb
var reference []byte

func Files() map[string][]byte {
	files := map[string][]byte{
		"adapters.rb":  bytes.Join([][]byte{adapters, textHelpers()}, []byte("\n")),
		"integers.rb":  integers,
		"logging.rb":   logging,
		"reference.rb": reference,
	}
	maps.Copy(files, database.Files())
	maps.Copy(files, network.Files())
	return files
}
