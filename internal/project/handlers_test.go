package project_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/project"
)

// Only the synthetic package below is converted and exercised in Rails.
func TestFlowIsNotAnEndpointOrAnImplicitBinding(t *testing.T) {
	input, root := t.TempDir(), t.TempDir()
	src := `package web
import "net/http"
func gate(next http.HandlerFunc) http.HandlerFunc {
 return func(w http.ResponseWriter,r *http.Request){
  if r.Header.Get("X-Mode")!="sample"{w.WriteHeader(403);return}
  next(w,r)
 }
}
func show(w http.ResponseWriter,r *http.Request) {
 if r.Method=="HEAD" {w.WriteHeader(204);return}
 w.Write([]byte("hello"))
}
func ready(w http.ResponseWriter,r *http.Request){w.WriteHeader(204)}
func install(){
 http.HandleFunc("GET /ready",ready)
 http.HandleFunc("GET /show",gate(show))
}`
	if err := os.WriteFile(filepath.Join(input, "web.go"), []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	p, err := project.Inspect(project.Options{Root: input, Direction: "to-rails"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Application.Endpoints) != 1 || p.Application.Endpoints[0].Route.Path != "/ready" || p.Parts["flows"].Converted != 1 {
		t.Fatal(p)
	}
	r := p.Parts["flows"].Report.(flows.Report)
	f := r.Flows[0]
	if len(f.Hooks) != 1 || f.Hooks[0].Kind != "around" || f.Binding != (flows.Binding{"GET", "/show", "gate(show)"}) {
		t.Fatal(f)
	}
	if _, err := p.Generate(false); err == nil {
		t.Fatal("translated an incomplete project without --partial")
	}
	files, err := p.Generate(true)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(expect string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "ruby", "-e", `
require_relative "config/environment"
require "rack/mock"
client = Rack::MockRequest.new(Rails.application)
p [client.get("/ready").status, client.get("/show").status,
   client.get("/show", "HTTP_X_MODE"=>"sample").status,
   client.request("HEAD", "/show", "HTTP_X_MODE"=>"sample").status]
`)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "RAILS_ENV=test")
		data, err := cmd.CombinedOutput()
		if err != nil || !bytes.Contains(data, []byte(expect)) {
			t.Fatalf("%s: %v", data, err)
		}
	}
	check("[204, 501, 501, 501]")
	edit := fmt.Sprintf(`require_relative "../parts"
  key = ["GET", "/show", "gate(show)"]
  hooks = {%q => ->(env, state, inner) { env["HTTP_X_MODE"] == "sample" ? inner.call : [403, {}, []] }}
  HANDLERS = {key => ShiftedFlows.bind(key, hooks)}.freeze`, f.Wrapper)
	path := "config/handlers.rb"
	data := bytes.Replace(files[path], []byte("HANDLERS = {}.freeze"), []byte(edit), 1)
	if err := os.WriteFile(filepath.Join(root, path), data, 0600); err != nil {
		t.Fatal(err)
	}
	check("[204, 403, 200, 204]")
}
