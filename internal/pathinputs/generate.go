package pathinputs

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/pathinputs/decimal"
)

//go:embed paths.rb.txt
var library []byte

// Generate builds readers for the checked expressions only. No handler,
// surrounding SQL operation or form parser is implicitly installed.
func Generate(report Report) (map[string][]byte, error) {
	if len(report.Inputs) == 0 {
		return nil, fmt.Errorf("no supported path input")
	}
	type reader struct {
		binding flows.Binding
		key     string
	}
	seen := map[reader]bool{}
	for _, entry := range report.Inputs {
		k := reader{entry.Binding, entry.Key}
		if seen[k] {
			return nil, fmt.Errorf("ambiguous path input at %q", entry.Key)
		}
		seen[k] = true
	}
	data, err := json.Marshal(report.Inputs)
	if err != nil {
		return nil, err
	}
	code := bytes.Replace(library, []byte("DECIMAL_PARSER\n"), []byte(decimal.Ruby), 1)
	return map[string][]byte{"paths.rb": bytes.Replace(code, []byte("PATH_DATA"), data, 1)}, nil
}
