// Package services provides the generated adapters for runtime services.
package services

import _ "embed"

//go:embed services.go.txt
var network []byte

//go:embed redis.go.txt
var cache []byte

func Files() map[string][]byte {
	return map[string][]byte{"services.go": network, "redis.go": cache}
}
