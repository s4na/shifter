// Package segments recognizes the portable subset of Rails path constraints.
package segments

import _ "embed"

//go:embed segments.rb
var source string

// Source supplies the route reader's static path grammar.
func Source() string { return source }
