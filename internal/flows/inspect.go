// Package flows preserves the order of branches and early returns in a
// partially migrated HTTP handler. Every opaque operation needs a binding.
package flows

import (
	"fmt"
	"go/ast"
	"go/token"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/flows/control"
	"github.com/s4na/shifter/internal/flows/iteration"
	"github.com/s4na/shifter/internal/flows/outcomes"
	"github.com/s4na/shifter/internal/responses"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/gohandler"
	"github.com/s4na/shifter/internal/routes/gopattern"
	"github.com/s4na/shifter/internal/routes/registration"
)

type Report struct {
	Flows  []Flow         `json:"flows"`
	Issues []routes.Issue `json:"issues"`
}

// Binding is the exact key accepted by config/handlers.rb. The registration
// location alone cannot distinguish repeated calls to one route helper.
type Binding [3]string

type Flow struct {
	ResultOption *bool    `json:"result_option,omitempty"`
	Binding      Binding  `json:"binding"`
	Source       string   `json:"source"`
	Wrapper      string   `json:"wrapper,omitempty"`
	Hooks        []Hook   `json:"hooks"`
	Replies      []string `json:"replies,omitempty"`
	Steps        []Step   `json:"steps"`
}

type Hook struct {
	Render *Render `json:"render,omitempty"`
	Check  *Check  `json:"check,omitempty"`
	// Guard identifies the wrapper declaration and, for methods, the
	// receiver variable at registration. No access rule is inferred.
	Guard *Guard `json:"guard,omitempty"`
	// Responder is an optional local declaration the caller may implement
	// once in place of individual finish hooks. Its body remains manual.
	Responder string `json:"responder,omitempty"`
	Key       string `json:"key"`
	End       string `json:"end"`
	Kind      string `json:"kind"`
	Result    string `json:"result,omitempty"`
}

type Step struct {
	Failure *outcomes.Failure `json:"failure,omitempty"`
	Lookup  *control.Lookup   `json:"lookup,omitempty"`
	Query   string            `json:"query,omitempty"`
	Rows    *iteration.Rows   `json:"rows,omitempty"`
	Range   *iteration.Header `json:"range,omitempty"`
	Op      string            `json:"op"`
	Key     string            `json:"key,omitempty"`
	Result  string            `json:"result,omitempty"`
	Value   string            `json:"value,omitempty"`
	Not     bool              `json:"not,omitempty"`
	Then    []Step            `json:"then,omitempty"`
	Else    []Step            `json:"else,omitempty"`
}

// Inspect uses the same parsed package and reply locations as responses.
// The caller supplies only routes that do not have a complete implementation.
func Inspect(pkg *gohandler.Package, pending []routes.Route, replies responses.Report) Report {
	report := Report{Flows: []Flow{}, Issues: []routes.Issue{}}
	possible := map[Binding][]routes.Route{}
	for _, r := range pending {
		k := Binding{r.Method, r.Path, r.Target}
		possible[k] = append(possible[k], r)
	}
	known := reviewed(replies)
	pkg.Registrations.Walk(func(site registration.Site) {
		p := pkg.Pos.PositionFor(site.Node.Pos(), false)
		pat := gopattern.Parse(site.Pattern)
		k := Binding{pat.Method, pat.Path, registration.Target(pkg.Pos, site.Handler)}
		matches := possible[k]
		if len(matches) != 1 || matches[0].File != p.Filename || matches[0].Line != p.Line {
			return
		}
		delete(possible, k)
		f, reason := plan(pkg, site, k, known)
		if reason != "" {
			report.Issues = append(report.Issues, routes.Issue{File: p.Filename, Line: p.Line, Reason: reason})
			return
		}
		report.Flows = append(report.Flows, f)
	}, func(ast.Node, string) { /* registration issues already belong to the application */ })
	for _, r := range pending {
		if _, ok := possible[Binding{r.Method, r.Path, r.Target}]; ok {
			report.Issues = append(report.Issues, routes.Issue{File: r.File, Line: r.Line, Reason: "missing or ambiguous handler registration"})
		}
	}
	return report
}

// A reply that needs additional headers or cookies must be completed in
// a manual hook. Never use the standalone reply to drop those effects.
func reviewed(replies responses.Report) map[string]bool {
	type line struct {
		file   string
		number int
	}
	blocked := map[line]bool{}
	for _, i := range replies.Issues {
		blocked[line{i.File, i.Line}] = true
	}
	out := map[string]bool{}
	for _, r := range replies.Responses {
		if r.Kind != "json_body" && !blocked[line{r.File, r.Line}] {
			out[r.Key] = true
		}
	}
	return out
}

type builder struct {
	operations control.Plan
	*gohandler.Package
	h                   gohandler.Handler
	flow                Flow
	known               map[string]bool
	branches, automatic int
	method              bool
}

func plan(pkg *gohandler.Package, site registration.Site, k Binding, known map[string]bool) (Flow, string) {
	h, wrapped := pkg.Resolve(site.Handler)
	var option *bool
	if h.Body == nil {
		var flag bool
		if h, flag, wrapped = pkg.ResultHandler(site.Handler); wrapped {
			option = &flag
			known = nil
		}
	}
	if h.Body == nil || pkg.Replaced(h.Body, h.Writer) {
		return Flow{}, "expected a local handler using its original writer"
	}
	operations, ok := control.Inspect(pkg, h)
	if !ok {
		return Flow{}, "unsupported jumps, control flow, deferred call or nested function"
	}
	b := builder{operations: operations, Package: pkg, h: h, known: known, method: pkg.StableMethod(h)}
	b.flow = Flow{ResultOption: option, Binding: k, Source: b.at(h.Body.Pos()), Hooks: []Hook{}}
	if wrapped {
		b.flow.Wrapper = b.hook("around", site.Handler.Pos(), site.Handler.End(), "")
		b.flow.Hooks[0].Guard = b.guard(site.Handler)
	}
	steps, falls, err := b.block(h.Body.List, 0)
	if err != nil {
		return Flow{}, err.Error()
	}
	if falls && option != nil {
		return Flow{}, "missing result on a handler path"
	}
	if falls {
		key := b.hook("finish", h.Body.Rbrace, h.Body.End(), "")
		steps = append(steps, Step{Op: "finish", Key: key})
	}
	// A result wrapper receives its per-registration option even when the handler
	// delegates straight to a local function with no internal branch.
	if option == nil && (b.branches == 0 || b.automatic == 0) {
		return Flow{}, "no supported comparison, range, check, render call or fixed reply within a branching handler"
	}
	if !utf8.ValidString(b.flow.Source) || !utf8.ValidString(k[2]) {
		return Flow{}, "invalid source location"
	}
	b.flow.Steps = steps
	return b.flow, ""
}

func (b *builder) at(pos token.Pos) string {
	p := b.Pos.PositionFor(pos, false)
	return fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column)
}

func (b *builder) hook(kind string, start, end token.Pos, result string) string {
	key := b.at(start)
	b.flow.Hooks = append(b.flow.Hooks, Hook{Key: key, End: b.at(end), Kind: kind, Result: result})
	return key
}
