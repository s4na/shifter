// Package controllers provides the Rails controller ancestry and concern rules.
package controllers

import _ "embed"

//go:embed scope.rb
var scope string

//go:embed concerns.rb
var concerns string

func Source() string { return scope + "\n" + concerns }
