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

//go:embed read.rb.txt
var method []byte

// Generate joins reads only when there is also a checked SQL hook.
// Execution always requires an explicit database wrapper.
func Generate(r Report) (map[string][]byte, error) {
	if len(r.Plans) == 0 {
		return nil, fmt.Errorf("expected at least one SQL argument plan")
	}
	type key struct {
		binding         flows.Binding
		call, statement string
	}
	seen := map[key]bool{}
	var read []byte
	for _, p := range r.Plans {
		k := key{p.Binding, p.Call, p.Statement}
		if seen[k] {
			return nil, fmt.Errorf("duplicate SQL argument plan at %s", p.Call)
		}
		seen[k] = true
		if p.Read != nil {
			read = method
		}
	}
	data, err := json.Marshal(r.Plans)
	if err != nil {
		return nil, err
	}
	code := bytes.Replace(runtime, []byte("READ_METHOD\n"), read, 1)
	return map[string][]byte{"arguments.rb": bytes.Replace(code, []byte("ARGUMENT_DATA"), data, 1)}, nil
}
