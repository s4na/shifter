package railsserver

import (
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
)

// Ruby integers are unbounded. Wrap each arithmetic operation before a
// later comparison can observe it, not just the final JSON result.
const signed64 = `
  def signed64(n)
    ((n + (1 << 63)) % (1 << 64)) - (1 << 63)
  end
`

func writeCalculation(b *strings.Builder, e endpoint.Spec) error {
	if err := e.Validate(); err != nil {
		return err
	}
	exprs, err := e.Calculation.Expressions(true)
	if err != nil {
		return err
	}
	fmt.Fprintf(b, "    x = request.env.fetch(\"shifter.query_path\").fetch(%s)\n", rubyQuote(e.PathChecks[0].Name))
	b.WriteString("    fields = {\n")
	for i, field := range e.Calculation {
		fmt.Fprintf(b, "      %s => %s,\n", rubyQuote(field.Name), exprs[i])
	}
	fmt.Fprintf(b, "    }\n    reply(%d, %s, JSON.generate(fields) + \"\\n\")\n", e.Status, rubyQuote(e.MediaType()))
	return nil
}
