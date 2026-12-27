// Package stdlib provides the database and network boundary of a translated application.
package stdlib

import (
	_ "embed"
	"maps"

	"github.com/s4na/shifter/internal/gorails/stdlib/database"
	"github.com/s4na/shifter/internal/gorails/stdlib/network"
)

//go:embed adapters.rb
var adapters []byte

func Files() map[string][]byte {
	files := map[string][]byte{"adapters.rb": adapters}
	maps.Copy(files, database.Files())
	maps.Copy(files, network.Files())
	return files
}
