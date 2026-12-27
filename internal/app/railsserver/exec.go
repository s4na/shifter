package railsserver

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
)

//go:embed exec.rb.txt
var execRuntime []byte

func bindExec(b *strings.Builder, i int, e endpoint.Spec) {
	// Serialize the statement as data. rubyQuote also escapes interpolation.
	data, _ := json.Marshal(e.Exec)
	fmt.Fprintf(b, "  \"endpoint%d\" => ShiftedCommand.new(JSON.parse(%s, freeze: true), %d),\n", i, rubyQuote(string(data)), e.Status)
}
