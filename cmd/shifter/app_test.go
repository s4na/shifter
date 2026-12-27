package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func appFile(t *testing.T, root, name, source string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateGoApplication(t *testing.T) {
	dir := t.TempDir()
	appFile(t, dir, "config/routes.rb", `Rails.application.routes.draw do
  get "/labels/private", to: "labels#restricted"
  get "/labels/:id", to: "labels#show"
  get "/ready", to: "labels#ready"
  get "/banner", to: "labels#banner"
end`)
	appFile(t, dir, "app/controllers/labels_controller.rb", `class LabelsController < ActionController::API
  def restricted
    require_membership
    render json: { level: 5 }
  end
  def show
    render json: { ok: true, ids: [0, 4, nil] }, status: :accepted
  end
  def ready
    head :no_content
  end
  def banner
    render plain: "open"
  end
end`)
	dest := filepath.Join(t.TempDir(), "app")
	if err := run([]string{"app", "to-go", dir, dest}); err == nil {
		t.Fatal("untranslated check accepted")
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("unexpected output after failure")
	}
	args := []string{"app", "--partial", "to-go", dir, dest}
	if err := run(args); err != nil {
		t.Fatal(err)
	}
	if err := run(args); err == nil {
		t.Fatal("reused existing output")
	}
	// The generated program has no dependency on the plan or the input app.
	if err := os.Remove(filepath.Join(dest, "shifter.json")); err != nil {
		t.Fatal(err)
	}
	appFile(t, dest, "main_test.go", `package main
import ("net/http/httptest"; "testing")
func TestProgram(t *testing.T){
 h,err:=Handler(nil)
 if err!=nil{t.Fatal(err)}
 for _,tc:=range []struct{path string; code int; body string}{
  {"/labels/1",202,"{\"ids\":[0,4,null],\"ok\":true}"},
  {"/labels/private",501,""},
  {"/ready",204,""},
  {"/banner",200,"open"},
 }{
  w:=httptest.NewRecorder()
  h.ServeHTTP(w,httptest.NewRequest("GET",tc.path,nil))
  if w.Code!=tc.code || w.Body.String()!=tc.body{t.Fatal(tc.path,w.Code,w.Body.String())}
 }
}
`)
	cmd := exec.CommandContext(t.Context(), "go", "test", "-mod=readonly", "-vet=all", "./...")
	cmd.Dir = dest
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off", "GOTOOLCHAIN=local")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
}
