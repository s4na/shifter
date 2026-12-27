package main

import (
	"path/filepath"
	"testing"
)

func TestViewsRequireReviewAndStaySeparateFromTheHandler(t *testing.T) {
	src := t.TempDir()
	appFile(t, src, "config/routes.rb", `Rails.application.routes.draw do
 get "tiles", to: "tiles#index"
end`)
	appFile(t, src, "app/controllers/tiles_controller.rb", `class TilesController < ActionController::API
 def index
  check_access
 end
end`)
	appFile(t, src, "app/views/tiles/index.json.jbuilder", `json.label @tile.label`)
	appFile(t, src, "app/views/tiles/extra.json.jbuilder", `json.label current_label if signed_in?`)
	appFile(t, src, "app/views/tiles/action.json.jbuilder", `check_access; json.label current_label`)
	out := filepath.Join(t.TempDir(), "library")
	for _, target := range []string{"to-rails", "to-go"} {
		if err := run([]string{"views", target, src, out}); err == nil {
			t.Fatal(target)
		}
	}
	if err := run([]string{"views", "--partial", "to-go", src, out}); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "project")
	if err := run([]string{"project", "--partial", "to-go", src, dest}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"views.json", "plan.go", "render.go", "compose.go", "values.go", "views.go"} {
		if projectFile(t, dest, "parts/views/"+file) != projectFile(t, out, file) {
			t.Fatal(file)
		}
	}
	appFile(t, dest, "view_test.go", `package main
import("net/http/httptest";"testing";"example.invalid/translated/parts/views")
func TestLibrary(t *testing.T){
 data,err:=views.Render("tiles/index.json.jbuilder",map[string]any{"@tile":map[string]any{"label":"day","other":0}})
 if err!=nil||string(data)!="{\"label\":\"day\"}"{t.Fatal(string(data),err)}
 data,err=views.Render("tiles/extra.json.jbuilder",map[string]any{"signed_in?":false})
 if err!=nil||string(data)!="{}"{t.Fatal(string(data),err)}
 handler,err:=Handler(nil)
 if err!=nil{t.Fatal(err)}
 w:=httptest.NewRecorder()
 handler.ServeHTTP(w,httptest.NewRequest("GET","/tiles",nil))
 if w.Code!=501{t.Fatal(w.Code)}
}`)
	projectProcess(t, dest, "go", "test", "-count=1", "./...")
}
