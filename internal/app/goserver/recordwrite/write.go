// Package recordwrite generates handlers and shared files for Rails record mutations.
package recordwrite

import (
	_ "embed"
	"fmt"
	"go/format"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/params"
)

//go:embed write.go.txt
var writeRuntime string

//go:embed presence.go.txt
var presenceRuntime string

// Set collects the filters required by one generated server.
type Set struct {
	filters  params.Report
	presence bool
}

// Handler writes a mutation body and assigns a unique filter name for this endpoint.
func (s *Set) Handler(b *strings.Builder, e endpoint.Spec, i int) {
	w := e.Write
	fmt.Fprintf(b, "app.mutate(w,r,mutation{action:%q,table:%q,pathKey:%q,status:%d,media:%q,record:%t,\n",
		w.Action, w.Table, w.PathKey, e.Status, e.ContentType, w.Record)
	if w.Filter != nil {
		f := *w.Filter
		f.Name = fmt.Sprintf("endpoint%d", i)
		s.filters.Filters = append(s.filters.Filters, f)
		fmt.Fprintf(b, "filter:func(body []byte)(map[string]any,error){return params.Object(%q,body)},\n", f.Name)
	}
	if len(w.RequiredStrings) > 0 {
		s.presence = true
		fmt.Fprintf(b, "required:%#v,\n", w.RequiredStrings)
	}
	b.WriteString("columns:[]column{")
	for _, c := range e.Fields {
		fmt.Fprintf(b, "{%q,%q,%t},", c.Name, c.Kind, c.Nullable)
	}
	b.WriteString("}})\n")
}

// NeedsParams reports whether any handler imports the generated filter package.
func (s *Set) NeedsParams() bool { return len(s.filters.Filters) > 0 }

// Generate adds the shared mutation runtime and any required filters.
func (s *Set) Generate(files map[string][]byte) error {
	if s.NeedsParams() {
		src, err := params.Generate(s.filters, false)
		if err != nil {
			return err
		}
		files["params/params.go"] = src["params.go"]
	}
	fields, check, runtime := "", "", writeRuntime
	rejected := "http.StatusBadRequest"
	if s.presence {
		fields = "\nrequired []string"
		check = "if !m.validRecord(w,r,tx,data) {return}\n"
		rejected = "m.filterFailure(r,app.db,raw)"
		runtime += presenceRuntime
	}
	runtime = strings.NewReplacer("/* required fields */", fields, "/* validate input */", check, "/* filter failure */", rejected).Replace(runtime)
	src, err := format.Source([]byte(runtime))
	if err != nil {
		return err
	}
	files["writes.go"] = src
	return nil
}
