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

func bindAction(files map[string][]byte, b *strings.Builder, i int, checks []endpoint.PathCheck) {
	action := fmt.Sprintf("ShiftedController.action(:endpoint%d)", i)
	if len(checks) > 0 {
		files["config/path_checks.rb"] = []byte(strings.Replace(pathRuntime, "DECIMAL_PARSER\n", decimal.Ruby, 1))
		data, _ := json.Marshal(checks)
		action = fmt.Sprintf("ShiftedQueryPath.bind(%s, JSON.parse(%s, freeze: true))", action, rubyQuote(string(data)))
	}
	fmt.Fprintf(b, "  \"endpoint%d\" => %s,\n", i, action)
}
