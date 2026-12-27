package sqllinks

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed reads.rb.txt
var library []byte

// Generate includes only the checked read plans. Unresolved calls and
// writes are visible in the project report, never in the executable part.
func Generate(report Report) (map[string][]byte, error) {
	if len(report.Reads) == 0 {
		return nil, fmt.Errorf("no supported scalar read")
	}
	keys := make(map[[4]string]bool)
	for _, read := range report.Reads {
		key := [4]string{read.Binding[0], read.Binding[1], read.Binding[2], read.Hook}
		if keys[key] {
			return nil, fmt.Errorf("ambiguous scalar read for hook %q", read.Hook)
		}
		keys[key] = true
	}
	payload, err := json.Marshal(report.Reads)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"reads.rb": bytes.Replace(library, []byte("READ_DATA"), payload, 1)}, nil
}
