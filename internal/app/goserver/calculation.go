package goserver

import (
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
)

func writeCalculation(b *strings.Builder, e endpoint.Spec) error {
	if err := e.Validate(); err != nil {
		return err
	}
	check := e.PathChecks[0]
	fmt.Fprintf(b, "x,pathErr:=strconv.ParseInt(r.PathValue(%q),10,%d)\nif pathErr!=nil{%s;return}\n", check.Name, check.Bits, goFailure(check.Failure))
	exprs, err := e.Calculation.Expressions(false)
	if err != nil {
		return err
	}
	fmt.Fprintf(b, "sendJSON(w,%d,%q,map[string]any{", e.Status, e.MediaType())
	for i, field := range e.Calculation {
		fmt.Fprintf(b, "%q:%s,", field.Name, exprs[i])
	}
	b.WriteString("})\n")
	return nil
}
