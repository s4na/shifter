package goserver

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

func writeGoMutation(b *strings.Builder, e endpoint.Spec, i int, filters *params.Report) {
	w := e.Write
	fmt.Fprintf(b, "app.mutate(w,r,mutation{action:%q,table:%q,pathKey:%q,status:%d,media:%q,record:%t,\n",
		w.Action, w.Table, w.PathKey, e.Status, e.ContentType, w.Record)
	if w.Filter != nil {
		f := *w.Filter
		f.Name = fmt.Sprintf("endpoint%d", i)
		filters.Filters = append(filters.Filters, f)
		fmt.Fprintf(b, "filter:func(body []byte)(map[string]any,error){return params.Object(%q,body)},\n", f.Name)
	}
	b.WriteString("columns:[]column{")
	for _, c := range e.Fields {
		fmt.Fprintf(b, "{%q,%q,%t},", c.Name, c.Kind, c.Nullable)
	}
	b.WriteString("}})\n")
}

func emitGoWrites(files map[string][]byte, filters params.Report) error {
	if len(filters.Filters) > 0 {
		src, err := params.Generate(filters, false)
		if err != nil {
			return err
		}
		files["params/params.go"] = src["params.go"]
	}
	src, err := format.Source([]byte(writeRuntime))
	if err != nil {
		return err
	}
	files["writes.go"] = src
	return nil
}
