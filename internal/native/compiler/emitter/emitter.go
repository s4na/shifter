// Package emitter translates a method, closure or initializer into Go.
// Its caller resolves application-specific constants and method bindings.
package emitter

import _ "embed"

//go:embed syntax.rb
var syntax string

//go:embed cases.rb
var cases string

//go:embed expressions.rb
var expressions string

//go:embed parameters.rb
var parameters string

//go:embed functions.rb
var functions string

// Source defines the trusted Prism reader's Syntax and Function helpers.
// Function delegates constant, check_call and check_selector to its context.
func Source() string {
	return syntax + "\n" + cases + "\n" + expressions + "\n" + parameters + "\n" + functions
}
