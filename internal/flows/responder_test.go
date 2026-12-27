package flows_test

import (
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/flows"
)

const guarded = `package main
import "net/http"

type server struct{}
func (s server) register(m *http.ServeMux) {
 m.HandleFunc("GET /show", guard(s.show))
 m.HandleFunc("POST /show", guard(s.show))
}
func guard(next http.HandlerFunc)http.HandlerFunc{return protect(next)}
func (s server) fail(w http.ResponseWriter, problem error) {
 record(problem)
 http.Error(w,"Try later",503)
}
func (s server) show(w http.ResponseWriter, r *http.Request) {
 if problem:=check(); problem!=nil {s.fail(w,problem); return}
 if problem:=load(); nil==problem {send(w)} else {s.fail(w,problem);return}
 finish(w)
}
`

func shared(f flows.Flow) []flows.Hook {
	var out []flows.Hook
	for _, h := range f.Hooks {
		if h.Responder != "" {
			out = append(out, h)
		}
	}
	return out
}

func TestOnlyCurrentResultCanUseAnErrorFunction(t *testing.T) {
	report, _ := scan(t, guarded)
	if len(report.Flows) != 2 {
		t.Fatal(report)
	}
	for _, f := range report.Flows {
		calls := shared(f)
		if len(calls) != 2 || calls[0].Kind != "finish" || calls[1].Kind != "finish" || calls[0].Responder != calls[1].Responder || calls[0].Responder != "web.go:10:1" {
			t.Fatal(f)
		}
	}
	plain := one("if err:=check(); !(nil==err) {failed(w,err);return}\nw.WriteHeader(204)") + "\nfunc failed(http.ResponseWriter,error) {}"
	if report, _ := scan(t, plain); len(report.Flows) != 1 || len(shared(report.Flows[0])) != 1 {
		t.Fatal(report)
	}
}

func TestKeepManualErrorPathsWhenInputsOrEffectsDiffer(t *testing.T) {
	for label, change := range map[string][2]string{
		"another receiver":     {"s.fail(w,problem)", "other.fail(w,problem)"},
		"overwritten receiver": {"if problem:=check()", "s=server{};if problem:=check()"},
		"writer":               {"s.fail(w,problem)", "s.fail(output,problem)"},
		"result":               {"s.fail(w,problem)", "s.fail(w,prior)"},
		"transformation":       {"s.fail(w,problem)", "s.fail(w,wrap(problem))"},
		"work before":          {"s.fail(w,problem)", "audit(); s.fail(w,problem)"},
		"work after":           {"s.fail(w,problem)", "s.fail(w,problem); audit()"},
		"shadowing":            {"s.fail(w,problem)", "problem:=replace();s.fail(w,problem)"},
		"wrong signature":      {"problem error", "problem any"},
		"nil branch":           {"problem!=nil", "problem==nil"},
		"else branch":          {"nil==problem", "nil!=problem"},
	} {
		t.Run(label, func(t *testing.T) {
			src := strings.ReplaceAll(guarded, change[0], change[1])
			report, _ := scan(t, src)
			if len(report.Flows) != 2 {
				t.Fatal(report)
			}
			for _, f := range report.Flows {
				expected := 0
				if label == "nil branch" || label == "else branch" {
					expected = 1
				}
				if len(shared(f)) != expected {
					t.Fatal(shared(f))
				}
			}
		})
	}
}
