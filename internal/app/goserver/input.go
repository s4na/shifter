package goserver

import (
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
)

// Generate private field identifiers. Only a validated wire key goes
// into a struct tag. Return expressions indexed by the original wire key.
func decodeInput(b *strings.Builder, in *endpoint.JSONInput) map[string]string {
	if in == nil {
		return nil
	}
	keys := map[string]string{}
	types := map[string]string{"string": "string", "integer": "int64", "boolean": "bool"}
	b.WriteString("var input struct{\n")
	for i, f := range in.Fields {
		kind := types[f.Kind]
		if f.Nullable {
			kind = "*" + kind
		}
		fmt.Fprintf(b, "F%d %s %q\n", i, kind, fmt.Sprintf("json:%q", f.Name))
		keys[f.Name] = fmt.Sprintf("input.F%d", i)
	}
	b.WriteString("}\ndecoder:=json.NewDecoder(http.MaxBytesReader(w,r.Body,1048576))\n")
	if in.Strict {
		b.WriteString("decoder.DisallowUnknownFields()\n")
	}
	fmt.Fprintf(b, "if decoder.Decode(&input)!=nil || decoder.Decode(new(json.RawMessage))!=io.EOF{%s;return}\n", goFailure(in.Failure))
	return keys
}
