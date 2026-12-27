package flows

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed flows.rb.txt
var template []byte

// Generate produces one project component. No route is registered here.
func Generate(report Report) (map[string][]byte, error) {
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
