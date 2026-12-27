// Package database emits Ruby adapters for Go database/sql calls.
package database

import _ "embed"

//go:embed database.rb
var database []byte

//go:embed scan.rb
var scan []byte

func Files() map[string][]byte {
	return map[string][]byte{"database.rb": database, "scan.rb": scan}
}
