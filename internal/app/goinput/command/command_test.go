package command_test

import (
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/command"
	"github.com/s4na/shifter/internal/routes/discovery"
)

func TestWriteBindingsFollowSQLOrder(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "demo", "go", "commands")
	pkg, err := binding.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := discovery.Go(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, route := range registered.Routes {
		if route.Method != "PATCH" || route.Path != "/bulbs/:id/:label" {
			continue
		}
		h, reason := pkg.Lookup(route)
		if reason != "" {
			t.Fatal(reason)
		}
		ep := command.Analyze(pkg, h)
		if ep == nil || ep.Exec == nil || len(ep.Exec.Bindings) != 2 || ep.Exec.Bindings[0].Path != "label" || ep.Exec.Bindings[1].Path != "id" {
			t.Fatal(ep)
		}
		h.Route.Path = "/bulbs/:id"
		if command.Analyze(pkg, h) != nil {
			t.Fatal("accepted missing parameter")
		}
		return
	}
	t.Fatal("expected a PATCH handler")
}
