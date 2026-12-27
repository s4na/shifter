package program

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"slices"
	"strings"
	"text/template"

	"github.com/s4na/shifter/internal/railsflows/negotiation"
)

//go:embed views.go.txt
var viewRuntime []byte

//go:embed bodies.go.txt
var bodyRuntime []byte

//go:embed flows.go.txt
var runtime string

var flowTemplate = template.Must(template.New("actions").Parse(runtime))

// Only import libraries that a plan can actually call.
type libraries struct {
	Replies, Filters, Paths, Views, Bodies, Rescues, Flashes, Formats bool
	Data                                                              string
}

func (l libraries) Inputs() bool { return l.Filters || l.Paths }

func (l *libraries) response(h Hook) error {
	canSend := func(status int) bool {
		return h.Kind == "finish" && status >= 200 && status <= 599 && status != 204 && status != 205 && status != 304
	}
	if v := h.View; v != nil {
		if !canSend(v.Status) || len(h.Inputs) != 0 || !strings.HasSuffix(v.Name, ".json.jbuilder") {
			return fmt.Errorf("invalid view response")
		}
		l.Views = true
	}
	if b := h.Body; b != nil {
		if !canSend(b.Status) || b.Source == "" || (b.Kind != "json" && b.Kind != "plain") || h.View != nil {
			return fmt.Errorf("invalid dynamic response")
		}
		l.Bodies = true
	}
	return nil
}

func (l *libraries) inputs(uses []Use, bindings []Binding) error {
	sites := map[string]bool{}
	for _, u := range uses {
		switch u.Kind {
		case "filter":
			if u.Filter == "" || u.Path != "" {
				return fmt.Errorf("invalid filter")
			}
			l.Filters = true
		case "path":
			if u.Path == "" || u.Filter != "" {
				return fmt.Errorf("invalid path input")
			}
			for _, b := range bindings {
				if !slices.Contains(strings.Split(b[1], "/"), ":"+u.Path) {
					return fmt.Errorf("missing path segment in binding")
				}
			}
			l.Paths = true
		default:
			continue
		}
		if u.Source == "" || sites[u.Source] {
			return fmt.Errorf("missing or ambiguous input site")
		}
		sites[u.Source] = true
	}
	return nil
}

// Generate serializes the control structure as data. No source expression
// or request value can become a Go identifier or executable code.
func (report Report) Generate() (map[string][]byte, error) {
	if len(report.Flows) == 0 {
		return nil, fmt.Errorf("expected at least one action plan")
	}
	bindings := map[Binding]bool{}
	var output libraries
	for _, f := range report.Flows {
		if len(f.Bindings) == 0 || f.Source == "" || len(f.Hooks) == 0 || f.Hooks[0].Key != f.Source || f.Hooks[0].Kind != "around" {
			return nil, fmt.Errorf("expected a binding and a required action wrapper")
		}
		if f.Hooks[0].View != nil || f.Hooks[0].Body != nil {
			return nil, fmt.Errorf("unexpected response on action wrapper")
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
			if h.Kind == "format" || h.Kind == "head_format" {
				output.Formats = true
			}
			if err := output.response(h); err != nil {
				return nil, err
			}
			if err := output.inputs(h.Inputs, f.Bindings); err != nil {
				return nil, err
			}
		}
		v := verifier{hooks: known}
		if !v.valid(f) {
			return nil, fmt.Errorf("invalid action steps or hooks")
		}
		output.Rescues = output.Rescues || len(f.Rescues) != 0
		output.Replies = output.Replies || v.replies
		output.Flashes = output.Flashes || v.flashes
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
	files := map[string][]byte{"flows.go": code}
	if output.Formats {
		files["negotiation/format.go"] = negotiation.Source()
	}
	if output.Views {
		files["views.go"] = viewRuntime
	}
	if output.Bodies {
		files["bodies.go"] = bodyRuntime
	}
	return files, nil
}

type verifier struct {
	hooks     map[string]string
	replies   bool
	flashes   bool
	operation bool
}

func (v *verifier) valid(f Flow) bool {
	if len(f.Steps) == 0 || !v.check(f.Steps, 0) {
		return false
	}
	if len(f.Rescues) > 0 && !v.operation {
		return false
	}
	seen := map[string]bool{}
	for _, c := range f.Rescues {
		if c.Source == "" || seen[c.Source] || len(c.Classes) == 0 || slices.Contains(c.Classes, "") ||
			len(c.Steps) == 0 || !v.check(c.Steps, 0) {
			return false
		}
		seen[c.Source] = true
	}
	return len(v.hooks) == 0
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
		if step.Flash != "" {
			if step.Op != "reply" || kind != "origin" || v.hooks[step.Flash] != "flash" {
				return false
			}
			delete(v.hooks, step.Flash)
			v.flashes = true
		}
		switch step.Op {
		case "if", "unless":
			v.operation = true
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
			v.operation = true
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
