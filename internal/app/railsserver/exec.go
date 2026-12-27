package railsserver

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
)

//go:embed exec.rb.txt
var execRuntime string

//go:embed input.rb.txt
var inputRuntime []byte

func bindExec(b *strings.Builder, i int, e endpoint.Spec) {
	// Serialize the statement as data. rubyQuote also escapes interpolation.
	data, _ := json.Marshal(e.Exec)
	fmt.Fprintf(b, "  \"endpoint%d\" => ShiftedCommand.new(JSON.parse(%s, freeze: true), %d),\n", i, rubyQuote(string(data)), e.Status)
}

func commandSource(input bool) []byte {
	binding := `    values = @command.fetch("bindings").map { |arg| path.fetch(arg.fetch("path").to_sym) }`
	if input {
		binding = `    if (spec = @command["input"])
      fields = ShiftedInput.new(spec).read(env["rack.input"])
      return failure(spec.fetch("failure")) unless fields
    end

    values = @command.fetch("bindings").map do |arg|
      arg.key?("field") ? fields.fetch(arg.fetch("field")) : path.fetch(arg.fetch("path").to_sym)
    end`
	}
	return []byte(strings.Replace(execRuntime, "    # bind arguments", binding, 1))
}
