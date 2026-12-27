package railsflows

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"text/template"
)

//go:embed flows.go.txt
var runtime string

var flowTemplate = template.Must(template.New("actions").Parse(runtime))

// Only import libraries that a plan can actually call.
type libraries struct {
	Replies, Filters bool
	Data             string
}

// Generate serializes the control structure as data. No source expression
// or request value can become a Go identifier or executable code.
func Generate(report Report) (map[string][]byte, error) {
	if len(report.Flows) == 0 {
		return nil, fmt.Errorf("expected at least one action plan")
	}
	bindings := map[Binding]bool{}
	var output libraries
	for _, f := range report.Flows {
		if len(f.Bindings) == 0 || f.Source == "" || len(f.Hooks) == 0 || f.Hooks[0].Key != f.Source || f.Hooks[0].Kind != "around" {
			return nil, fmt.Errorf("expected a binding and a required action wrapper")
		}
		for _, b := range f.Bindings {
			if b[0] == "" || b[1] == "" || b[2] == "" || bindings[b] {
				return nil, fmt.Errorf("missing or ambiguous action binding")
			}
			bindings[b] = true
		}
		known := map[string]string{}
		for _, h := range f.Hooks[1:] {
			if h.Key == "" || h.Key == f.Source || h.Kind == "" || known[h.Key] != "" {
				return nil, fmt.Errorf("missing or duplicate hook key")
			}
			known[h.Key] = h.Kind
			sites := map[string]bool{}
			for _, u := range h.Inputs {
				if u.Kind != "filter" {
					continue
				}
				if u.Source == "" || u.Filter == "" || sites[u.Source] {
					return nil, fmt.Errorf("missing or ambiguous filter site")
				}
				sites[u.Source], output.Filters = true, true
			}
		}
		v := verifier{hooks: known}
		if len(f.Steps) == 0 || !v.check(f.Steps, 0) || len(known) != 0 {
			return nil, fmt.Errorf("invalid action steps or hooks")
		}
		output.Replies = output.Replies || v.replies
	}
	data, err := json.Marshal(report.Flows)
	if err != nil {
		return nil, err
	}
	output.Data = string(data)
	var src bytes.Buffer
	if err := flowTemplate.Execute(&src, output); err != nil {
		return nil, err
	}
	code, err := format.Source(src.Bytes())
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"flows.go": code}, nil
}

type verifier struct {
	hooks   map[string]string
	replies bool
}

func (v *verifier) check(steps []Step, depth int) bool {
	if depth > 24 {
		return false
	}
	for _, step := range steps {
		kind := v.hooks[step.Key]
		delete(v.hooks, step.Key)
		if step.Segment != "" {
			if step.Op != "reply" || kind != "origin" || v.hooks[step.Segment] != "segment" {
				return false
			}
			delete(v.hooks, step.Segment)
		}
		switch step.Op {
		case "if", "unless":
			if kind != "predicate" || !v.check(step.Then, depth+1) || !v.check(step.Else, depth+1) {
				return false
			}
		case "format":
			if kind != "format" || len(step.Formats) == 0 {
				return false
			}
			for name, branch := range step.Formats {
				if name == "" || len(branch) == 0 || !v.check(branch, depth+1) {
					return false
				}
			}
		case "run", "finish":
			if kind != step.Op {
				return false
			}
		case "reply":
			if step.Reply == "" || (step.Key != "" && kind != "head_format" && kind != "origin") {
				return false
			}
			v.replies = true
		default:
			return false
		}
	}
	return true
}
