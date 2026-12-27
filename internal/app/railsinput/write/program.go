// Package write compiles Rails model writes from the selected action,
// loader and declarations. The parent supplies the shared syntax helpers.
package write

import _ "embed"

//go:embed presence.rb
var presence string

//go:embed record_write.rb
var recordWrite string

// Program defines RecordWrite for railsparse.WithSyntax.
func Program() string {
	return presence + "\n" + recordWrite
}
