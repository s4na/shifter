package compiler

import (
	"strings"
	"testing"
)

func TestRejectUnsupportedMethodArguments(t *testing.T) {
	for name, body := range map[string]string{
		"action":            "def show(scale:); end",
		"callback":          "before_action :check; def check(scale:); end; def show; end",
		"missing keyword":   "def show; mix(1); end",
		"unknown keyword":   "def show; mix(1, scale: 2, other: 3); end",
		"positional hash":   "def show; mix(1, {scale: 2}); end",
		"missing value":     "def show; mix(scale: 2); end",
		"extra value":       "def show; mix(1, 2, 3, scale: 4); end",
		"non-symbol key":    `def show; mix(1, "scale" => 2); end`,
		"splat":             "def show; mix(1, **{scale: 2}); end",
		"repeated optional": "def show; helper(1); end; def helper(_x, _x = 2); _x; end",
		"repeated block":    "def show; [[1, 2]].map { |_x, _x| _x }; end",
		"repeated keyword":  "def show; helper(1); end; def helper(_x, _x: 2); _x; end",
		"rest":              "def show(**options); end",
		"unsupported body":  "def show; helper(k: 1); end; def helper(k: missing); end",
		"constructor":       "class Meter; def initialize(scale:); end; end; def show; Meter.new; end",
		"block keyword":     "def show; [].map { |k:| k }; end",
	} {
		t.Run(name, func(t *testing.T) {
			source := "class MarksController < ActionController::API\n" + body +
				"\ndef mix(a, b = a, scale:); end\nend"
			got, err := CompileRoutes(map[string]string{"marks.rb": source}, map[string]string{"marks#show": "MarksController"})
			if err == nil || got != "" || !strings.Contains(err.Error(), "line ") {
				t.Fatalf("expected rejection without partial code, got %q, %v", got, err)
			}
		})
	}
}
