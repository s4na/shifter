package sqllinks

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
)

//go:embed reads.rb.txt
var library []byte

//go:embed records.rb.txt
var records []byte

// Generate includes only the checked read plans. Unresolved calls and
// writes are visible in the project report, never in the executable part.
func Generate(report Report) (map[string][]byte, error) {
	plans := slices.Concat(report.Reads, report.Records)
	if len(plans) == 0 {
		return nil, fmt.Errorf("no supported read")
	}
	keys := make(map[[4]string]bool)
	for _, read := range plans {
		key := [4]string{read.Binding[0], read.Binding[1], read.Binding[2], read.Hook}
		if keys[key] {
			return nil, fmt.Errorf("ambiguous read for hook %q", read.Hook)
		}
		keys[key] = true
	}
	payload, err := json.Marshal(plans)
	if err != nil {
		return nil, err
	}
	var extra []byte
	if len(report.Records) > 0 {
		extra = records
	}
	code := bytes.Replace(library, []byte("ROW_RUNTIME\n"), extra, 1)
	return map[string][]byte{"reads.rb": bytes.Replace(code, []byte("READ_DATA"), payload, 1)}, nil
}
