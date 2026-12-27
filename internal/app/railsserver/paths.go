package railsserver

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/pathinputs/decimal"
)

//go:embed paths.rb.txt
var pathRuntime string

func bindAction(b *strings.Builder, i int, checks []endpoint.PathCheck) {
	action := fmt.Sprintf("ShiftedController.action(:endpoint%d)", i)
	if len(checks) > 0 {
		data, _ := json.Marshal(checks)
		action = fmt.Sprintf("ShiftedQueryPath.bind(%s, JSON.parse(%s, freeze: true))", action, rubyQuote(string(data)))
	}
	fmt.Fprintf(b, "  \"endpoint%d\" => %s,\n", i, action)
}

// Only applications with a calculation need width checks. Preserve the
// original bytes of SQL-only applications when verifying a return trip.
func pathSource(numbers bool) []byte {
	guard := "        if error"
	if numbers {
		guard = `        bound = 1 << (check.fetch("bits", 64) - 1)
        if error || !value.between?(-bound, bound - 1)`
	}
	return []byte(strings.NewReplacer("DECIMAL_PARSER\n", decimal.Ruby, "CHECK_INTEGER", guard).Replace(pathRuntime))
}
