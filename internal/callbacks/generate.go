package callbacks

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"strconv"
	"strings"
)

//go:embed runtime.go.txt
var runtime string

// Program returns only the nonempty chains whose declarations all resolved.
// Missing keys cannot run. Keep partial inventories in the project report.
func (r Report) Program() (map[string][]Step, error) {
	program := map[string][]Step{}
	seen := map[string]bool{}
	for _, c := range r.Chains {
		if c.Target == "" || seen[c.Target] {
			return nil, fmt.Errorf("missing or duplicate callback target")
		}
		seen[c.Target] = true
		if len(c.Issues) > 0 || (len(c.Steps) == 0 && c.Rescue == nil) {
			continue
		}
		program[c.Target] = c.Steps
	}
	return program, nil
}

func Generate(report Report) (map[string][]byte, error) {
	program, err := report.Program()
	if err != nil {
		return nil, err
	}
	if len(program) == 0 {
		return nil, fmt.Errorf("no resolved callbacks")
	}
	type entry struct {
		Steps  []Step
		Rescue *Rescue
	}
	rules := map[string]entry{}
	for _, chain := range report.Chains {
		if steps, ok := program[chain.Target]; ok {
			rules[chain.Target] = entry{Steps: steps, Rescue: chain.Rescue}
		}
	}
	data, err := json.Marshal(rules)
	if err != nil {
		return nil, err
	}
	text := strings.Replace(runtime, "compiledPlan", strconv.Quote(string(data)), 1)
	code, err := format.Source([]byte(text))
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"callbacks.go": code}, nil
}
