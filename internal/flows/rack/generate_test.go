package rack_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/flows"
	"github.com/s4na/shifter/internal/flows/rack"
)

func TestLoadPlansWithoutReplies(t *testing.T) {
	if _, err := rack.Generate(flows.Report{}); err == nil {
		t.Fatal("empty report")
	}
	plan := flows.Flow{
		Binding: flows.Binding{"GET", "/preview", "show"},
		Hooks:   []flows.Hook{{Key: "approved", Kind: "predicate"}, {Key: "deny", Kind: "finish"}, {Key: "ready", Kind: "finish"}},
		Steps:   []flows.Step{{Op: "predicate", Key: "approved", Then: []flows.Step{{Op: "finish", Key: "ready"}}}, {Op: "finish", Key: "deny"}},
	}
	files, err := rack.Generate(flows.Report{Flows: []flows.Flow{plan}})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "flows.rb"), files["flows.rb"], 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("ruby", "-e", `
require_relative "flows"
binding = ["GET", "/preview", "show"]
hooks = {
 "approved" => ->(env,state){ env["enabled"] },
 "deny" => ->(*){ [403,{},[]] },
 "ready" => ->(*){ [204,{},[]] }
}
app = ShiftedFlows.bind(binding, hooks)
abort unless app.call({}).first == 501
abort unless app.call({"enabled"=>false}).first == 403
abort unless app.call({"enabled"=>true}).first == 204
`)
	command.Dir = dir
	if b, err := command.CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
}
