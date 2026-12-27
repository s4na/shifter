// Package values emits the value types and JSON codec used by a generated Rails app.
package values

import _ "embed"

//go:embed values.rb.txt
var values []byte

//go:embed json.rb.txt
var codec []byte

func Files() map[string][]byte {
	return map[string][]byte{"values.rb": values, "values_json.rb": codec}
}
