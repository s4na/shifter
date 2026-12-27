// Package network emits bounded external clients for translated Go applications.
package network

import _ "embed"

//go:embed http.rb
var http []byte

//go:embed redis.rb
var redis []byte

func Files() map[string][]byte {
	return map[string][]byte{"outbound.rb": http, "redis.rb": redis}
}
