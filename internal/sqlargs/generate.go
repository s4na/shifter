package sqlargs

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/s4na/shifter/internal/flows"
)

//go:embed arguments.rb.txt
var runtime []byte

// Generate builds argument lists only. Recognizing an input never grants
// permission to run a query, perform a write or skip surrounding operations.
func Generate(r Report) (map[string][]byte, error) {
	if len(r.Plans) == 0 {
		return nil, fmt.Errorf("expected at least one SQL argument plan")
	}
	type key struct {
		binding         flows.Binding
		call, statement string
	}
	seen := map[key]bool{}
	for _, p := range r.Plans {
		k := key{p.Binding, p.Call, p.Statement}
		if seen[k] {
			return nil, fmt.Errorf("duplicate SQL argument plan at %s", p.Call)
		}
		seen[k] = true
	}
	data, err := json.Marshal(r.Plans)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"arguments.rb": bytes.Replace(runtime, []byte("ARGUMENT_DATA"), data, 1)}, nil
}
