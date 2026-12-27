package negotiation

import (
	"bytes"
	_ "embed"
)

//go:embed format.go
var selector []byte

// Source copies the tested selector into editable Go servers.
func Source() []byte { return bytes.Clone(selector) }
