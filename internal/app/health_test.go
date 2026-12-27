package app

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

//go:embed testdata/health_probe_test.go
var frameworkProbe []byte

const railsProbe = `
require_relative "config/environment"
require "active_support/testing/time_helpers"
include ActiveSupport::Testing::TimeHelpers
client = Rack::MockRequest.new(Rails.application)
travel_to(Time.utc(2000, 1, 1)) do
  results = JSON.parse(STDIN.read).map do |method, path, accept|
    headers = { "HTTP_HOST" => "127.0.0.1" }
    headers["HTTP_ACCEPT"] = accept unless accept.empty?
    res = client.request(method, path, headers)
    { status: res.status, media: res["Content-Type"].to_s, vary: res["Vary"].to_s, body: res.body, location: res["Location"].to_s }
  end
  puts JSON.generate(results)
end
`

func serverFixture(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

type frameworkResponse struct {
	Status                      int
	Media, Vary, Body, Location string
}

func frameworkResponses(t *testing.T, dir string, input [][3]string, goTarget bool) []frameworkResponse {
	t.Helper()
	requests, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("ruby", "-e", railsProbe)
	if goTarget {
		for name, content := range map[string][]byte{"probe_test.go": frameworkProbe, "requests.json": requests} {
			if err := os.WriteFile(filepath.Join(dir, name), content, 0600); err != nil {
				t.Fatal(err)
			}
		}
		cmd = exec.Command("go", "test", "-count=1", ".")
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	}
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(requests)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v: %s %s", err, data, stderr.String())
	}
	if goTarget {
		data, err = os.ReadFile(filepath.Join(dir, "replies.json"))
		if err != nil {
			t.Fatal(err)
		}
	}
	var replies []frameworkResponse
	if err := json.Unmarshal(data, &replies); err != nil || len(replies) != len(input) {
		t.Fatalf("invalid replies: %v %s", err, data)
	}
	return replies
}

func frameworkSource(t *testing.T, routes string) string {
	t.Helper()
	return serverFixture(t, map[string][]byte{
		"Gemfile.lock": []byte(`GEM
  remote: https://rubygems.org/
  specs:
    actionpack (8.1.4.1)
    railties (8.1.4.1)
`),
		"config/routes.rb": []byte(routes),
		"config/environment.rb": []byte(`require "rails"
require "action_controller/railtie"
class Example < Rails::Application
  config.root = File.expand_path("..", __dir__)
  config.load_defaults 8.1
  config.eager_load = false
  config.logger = Logger.new(File::NULL)
  config.secret_key_base = SecureRandom.hex(64)
end
Rails.application.initialize!
`),
	})
}

func TestRailsHealthRoundTrip(t *testing.T) {
	root := frameworkSource(t, `Rails.application.routes.draw do
  get "ready", to: "rails/health#show"
  get "monitor" => "rails/health#show", defaults: { format: :json }
  get "ping", to: "rails/health#show", format: false
end`)
	convert := func(dir, direction string) string {
		t.Helper()
		p, err := Inspect(direction, dir)
		if err != nil || len(p.Endpoints) != 3 || len(p.Issues) != 0 {
			t.Fatal(err, p)
		}
		files, err := Generate(direction, p, false)
		if err != nil {
			t.Fatal(err)
		}
		return serverFixture(t, files)
	}
	goDir := convert(root, "to-go")
	restored := convert(goDir, "to-rails")
	inputs := [][3]string{
		{"GET", "/ready", ""},
		{"GET", "/ready.json", "text/html"},
		{"GET", "/ready", "application/json"},
		{"GET", "/ready", "text/html"},
		{"GET", "/ready", "*/*"},
		{"GET", "/ready", "text/plain"},
		{"GET", "/ready.html", "application/json"},
		{"GET", "/ready.json?format=html", ""},
		{"GET", "/ready?format=json", "text/html"},
		{"GET", "/monitor?format=html", ""},
		{"GET", "/monitor.html", ""},
		{"GET", "/ping?format=json", ""},
		{"HEAD", "/ready", ""},
		{"HEAD", "/ready", "application/json"},
	}
	before := frameworkResponses(t, root, inputs, false)
	after := frameworkResponses(t, restored, inputs, false)
	if before[0].Status != 200 || before[1].Body != `{"status":"up","timestamp":"2000-01-01T00:00:00Z"}` || before[5].Status != 406 {
		t.Fatal("unexpected framework behavior", before)
	}
	// Check the explicit fallback on Go for cases outside the supported subset.
	unsupported := [][3]string{
		{"GET", "/ready", "application/json, */*"},
		{"GET", "/ready", "application/json;q=0.5"},
		{"GET", "/ready.xml", ""},
		{"GET", "/ready?format=json&format=html", ""},
		{"GET", "/ready?format[]=json", ""},
	}
	middle := frameworkResponses(t, goDir, append(inputs, unsupported...), true)
	for i, input := range inputs {
		if before[i] != middle[i] || before[i] != after[i] {
			t.Errorf("%v: Rails %v, Go %v, restored %v", input, before[i], middle[i], after[i])
		}
	}
	for i, result := range middle[len(inputs):] {
		if result.Status != 501 || result.Body != "" {
			t.Errorf("%v: expected an unsupported request, got %v", unsupported[i], result)
		}
	}
}
