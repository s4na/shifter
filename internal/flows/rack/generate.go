// Package rack generates Rack handlers from reviewed Go control flow plans.
package rack

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"

	"github.com/s4na/shifter/internal/flows"
)

//go:embed flows.rb.txt
var template []byte

// Generate produces one project component. No route is registered here.
func Generate(report flows.Report) (map[string][]byte, error) {
	if len(report.Flows) == 0 {
		return nil, fmt.Errorf("no handler flows")
	}
	var require []byte
	for _, f := range report.Flows {
		if len(f.Replies) > 0 {
			require = []byte(`require_relative "../responses/responses"`)
			break
		}
	}
	payload, err := json.Marshal(report.Flows)
	if err != nil {
		return nil, err
	}
	ruby := bytes.Replace(template, []byte("# load responses"), require, 1)
	ruby = bytes.Replace(ruby, []byte("FLOW_DATA"), payload, 1)
	return map[string][]byte{"flows.rb": ruby}, nil
}
