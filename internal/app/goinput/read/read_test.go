package read_test

import (
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/app/goinput/binding"
	"github.com/s4na/shifter/internal/app/goinput/read"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/routes/discovery"
)

func TestEachReadNeedsItsOwnVerifiedQuery(t *testing.T) {
	root := filepath.Join("..", "..", "..", "..", "demo", "go")
	db, err := queries.Go(root)
	if err != nil || len(db.Queries) != 2 {
		t.Fatal(db, err)
	}
	pkg, err := binding.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	registered, err := discovery.Go(root)
	if err != nil || len(registered.Routes) != 2 {
		t.Fatal(registered, err)
	}
	for _, route := range registered.Routes {
		h, reason := pkg.Lookup(route)
		if reason != "" {
			t.Fatal(reason)
		}
		for _, query := range db.Queries {
			spec := read.Analyze(pkg, h, []queries.Query{query})
			if (spec != nil) != (query.Single == (route.Path == "/lamps/:id")) {
				t.Fatal(route, query, spec)
			}
			query.Line++
			if read.Analyze(pkg, h, []queries.Query{query}) != nil {
				t.Fatal("accepted a stale query")
			}
		}
	}
}
