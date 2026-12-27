// Package web emits Rails boot files and request/response adapters.
package web

import _ "embed"

//go:embed application.rb
var application []byte

//go:embed http.rb
var http []byte

//go:embed rack.rb
var rack []byte

func Files() map[string][]byte {
	return map[string][]byte{
		"config/application.rb": application,
		"config/environment.rb": []byte("require_relative 'application'\nRails.application.initialize!\n"),
		"config.ru":             []byte("require_relative 'config/environment'\nrun Rails.application\n"),
		"Gemfile":               []byte("source 'https://rubygems.org'\ngem 'railties', '~> 8.1.0'\ngem 'rackup'\ngem 'puma'\ngem 'sqlite3', '~> 2.0'\n"),
		"lib/http.rb":           http, "lib/rack.rb": rack,
	}
}
