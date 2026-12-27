package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestGoPathChecksRunBeforeTheQuery(t *testing.T) {
	data, err := os.ReadFile("testdata/typed/app.go")
	if err != nil {
		t.Fatal(err)
	}
	// Confirm that Ruby interpolation syntax in a Go message stays literal.
	src := strings.Replace(string(data), "Invalid area", "Invalid #{raise 'injected'}", 1)
	root := serverFixture(t, map[string][]byte{"app.go": []byte(src)})
	convert := func(dir, direction string) map[string][]byte {
		t.Helper()
		p, err := Inspect(direction, dir)
		if err != nil || len(p.Endpoints) != 1 || len(p.Issues) != 0 {
			t.Fatal(p, err)
		}
		files, err := Generate(direction, p, false)
		if err != nil {
			t.Fatal(err)
		}
		return files
	}
	first := convert(root, "to-rails")
	rails := serverFixture(t, first)
	goDir := serverFixture(t, convert(rails, "to-go"))
	if !reflect.DeepEqual(first, convert(goDir, "to-rails")) {
		t.Fatal("checks changed across conversions")
	}

	db := filepath.Join(t.TempDir(), "shelves.db")
	command := exec.CommandContext(t.Context(), "ruby", "-e", checkedRuby)
	command.Dir = rails
	command.Env = append(os.Environ(), "SHIFTER_DB="+db, "RAILS_ENV=test")
	if b, err := command.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
}

const checkedRuby = `
require "sqlite3"
db=SQLite3::Database.new(ENV.fetch("SHIFTER_DB"))
# No column affinity. A string "7" will not match the numeric key.
db.execute("CREATE TABLE books(id, area, title)")
db.execute("INSERT INTO books VALUES (7,3,'Oak'),(3,7,'Elm'),(-8,3,'Ash'),(0,0,'Zero'),
  (-9223372036854775808,9223372036854775807,'Bounds')")
require_relative "config/environment"
client=Rack::MockRequest.new(Rails.application)
bad="Invalid \#{raise 'injected'}\n"
[
 ["3/%2B007?id=8",200,"{\"title\":\"Oak\"}\n"],
 ["03/-8",200,"{\"title\":\"Ash\"}\n"],
 ["-0/0",200,"{\"title\":\"Zero\"}\n"],
 ["9223372036854775807/-9223372036854775808",200,"{\"title\":\"Bounds\"}\n"],
 ["3/8",404,"\"missing\"\n"],
 ["bad/bad",400,bad],
 ["9223372036854775808/7",400,bad],
 ["3/-9223372036854775809",422,""],
 ["3/7x",422,""],
 ["3/%207",422,""],
 ["3/0_7",422,""]
].each do |path,status,body|
  reply=client.get("/shelves/"+path)
  abort [path, reply.status, reply.body].inspect unless [reply.status,reply.body]==[status,body]
  if status==400
    abort "wrong headers" unless reply["content-type"]=="text/plain; charset=utf-8" && reply["x-content-type-options"]=="nosniff"
  elsif status==422
    abort "unexpected media type" if reply["content-type"]
  else
    abort "wrong media type" unless reply["content-type"]=="application/json"
  end
end
db.execute("DROP TABLE books")
abort "query error" unless client.get("/shelves/3/7").status==503
abort "guard order" unless client.get("/shelves/3/7x").status==422
db.close
`
