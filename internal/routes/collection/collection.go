// Package collection recognizes redirects independent of a resource's member ID.
package collection

import _ "embed"

//go:embed collection.rb
var source string

// Source is a Prism reader. The caller supplies the Rails mapper.
func Source() string { return source }
