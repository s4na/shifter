// Package storage emits the SQL implementation shared by native model operations.
package storage

import _ "embed"

//go:embed reads.go.txt
var reads []byte

//go:embed writes.go.txt
var writes []byte

//go:embed timestamps.go.txt
var timestamps []byte

//go:embed create.go.txt
var create []byte

func Files() map[string][]byte {
	return map[string][]byte{"reads.go": reads, "writes.go": writes, "timestamps.go": timestamps, "create.go": create}
}
