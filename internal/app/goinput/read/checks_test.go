package read_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/app/goinput"
	"github.com/s4na/shifter/internal/routes/discovery"
)

func checked(t *testing.T, source string) endpoint.Report {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "app.go"), []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := discovery.Go(root)
	if err != nil || len(r.Routes) != 1 {
		t.Fatal(r, err)
	}
	plan, err := goinput.Inspect(root, r)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestCheckedPathRead(t *testing.T) {
	src, err := os.ReadFile("../../testdata/typed/app.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(src)
	p := checked(t, text)
	if len(p.Issues) != 0 || len(p.Endpoints) != 1 {
		t.Fatal(p)
	}
	e := p.Endpoints[0]
	if len(e.PathChecks) != 2 || e.PathChecks[0].Name != "area" || e.PathChecks[0].Failure.Status != 400 ||
		e.PathChecks[1].Name != "id" || e.PathChecks[1].Failure.Status != 422 ||
		!slices.Equal(e.Args, []endpoint.Param{{Name: "id", Kind: endpoint.GoInt64}, {Name: "area", Kind: endpoint.GoInt64}}) {
		t.Fatal(e)
	}
	for _, test := range []struct{ old, sub string }{
		{"10, 64", "16, 64"},
		{"10, 64", "10, 32"},
		{"strconv.ParseInt", "custom.ParseInt"},
		{"r.PathValue", "another.PathValue"},
		{`r.PathValue("area")`, `r.PathValue("other")`},
		{"http.Error(w", "audit(); http.Error(w"},
		{"w.WriteHeader(422)", "w.WriteHeader(200)"},
		{"err != nil", "err == nil"},
		{"var item book", "id++; var item book"},
		{"err = s.db", "outside = s.db"},
		{", id, area)", ", id, id)"},
		{", id, area)", ", id, area+1)"},
		{"s.show)", "protected(s.show))"},
		{"http.StatusBadRequest)\n\t\treturn", "http.StatusBadRequest)"},
	} {
		t.Run(test.sub, func(t *testing.T) {
			modified := strings.Replace(text, test.old, test.sub, 1)
			if modified == text {
				t.Fatal("unchanged fixture")
			}
			p := checked(t, modified)
			if len(p.Endpoints) != 0 || len(p.Issues) == 0 {
				t.Fatal(p)
			}
		})
	}
}

func TestListWithCheckedAndRawPathArguments(t *testing.T) {
	data, err := os.ReadFile("../../../../demo/go/app.go")
	if err != nil {
		t.Fatal(err)
	}
	source := strings.NewReplacer(
		`"net/http"`, `"net/http"; number "strconv"`,
		"rows, err := api.DB", `hall,err:=number.ParseInt(r.PathValue("hall"),10,64)
 if err!=nil{http.NotFound(w,r);return}
 rows, err := api.DB`,
		`hall = ? ORDER BY id", r.PathValue("hall")`, `hall = ? AND id = ? ORDER BY id", r.PathValue("hall"),hall`,
		`mux.HandleFunc("GET /lamps/{id}", api.show)`, "",
	).Replace(string(data))
	p := checked(t, source)
	if len(p.Issues) != 0 || len(p.Endpoints) != 1 || p.Endpoints[0].Kind != "list" ||
		!slices.Equal(p.Endpoints[0].Args, []endpoint.Param{{Name: "hall", Kind: "string"}, {Name: "hall", Kind: endpoint.GoInt64}}) {
		t.Fatal(p)
	}
}
