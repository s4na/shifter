package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Both runtimes must expose JSON values before and after rereading the row.
func TestNativeJSONColumn(t *testing.T) {
	const schema = `ActiveRecord::Schema[8.1].define(version: 2026_01_01_000001) do
  create_table "packets", force: :cascade do |t|
    t.json "content"
    t.json "memo"
  end
end
`
	const source = `class Packet < ActiveRecord::Base
end

class PacketsController < ActionController::API
  def create
    packet = Packet.create!(content: JSON.parse(request.body.read))
    packet.update!(memo: { items: [packet.content] })
    render json: [packet.memo["items"], packet.reload.memo["items"], Packet.where(id: packet.id).pluck(:content)]
  end
end
`
	dir := t.TempDir()
	for name, body := range map[string]string{
		"app/controllers/packets_controller.rb": source,
		"db/schema.rb":                          schema,
		"config/routes.rb": `Rails.application.routes.draw do
  post "/packets", to: "packets#create"
end`,
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := ToGo(dir)
	if err != nil {
		t.Fatal(err)
	}
	files["values.json"] = []byte(`[null,false,true,9007199254740993,2.125,"123","[]",[],{},{"a":[1.0,null,false,"雪"]}]`)
	files["packet_test.go"] = []byte(`package main
import (
  "bytes"
  "database/sql"
  "encoding/json"
  "fmt"
  "net/http/httptest"
  "os"
  "testing"
)
func TestPackets(t *testing.T) {
  db, err := sql.Open("sqlite3", ":memory:")
  if err != nil { t.Fatal(err) }
  defer db.Close()
  db.SetMaxOpenConns(1)
  if _, err := db.Exec(initialSchema); err != nil { t.Fatal(err) }
  handler, err := NewHandler(db, "sqlite3")
  if err != nil { t.Fatal(err) }
  data, err := os.ReadFile("values.json")
  if err != nil { t.Fatal(err) }
  var values []json.RawMessage
  if err := json.Unmarshal(data, &values); err != nil { t.Fatal(err) }
  for _, value := range values {
    req := httptest.NewRequest("POST", "/packets", bytes.NewReader(value))
    req.Header.Set("Content-Type", "application/json")
    out := httptest.NewRecorder()
    handler.ServeHTTP(out, req)
    if out.Code != 200 || out.Body.String() != fmt.Sprintf("[[%s],[%s],[%s]]", value, value, value) {
      t.Fatalf("input %s returned %d %s", value, out.Code, out.Body.String())
    }
  }
}`)
	runFixture(t, files, exec.CommandContext(t.Context(), "ruby", "-raction_controller", "-ractive_record", "-rrack/mock", "-rjson", "-e", `
ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")
ActiveRecord::Schema.verbose = false
`+schema+source+`
client = Rack::MockRequest.new(PacketsController.action(:create))
JSON.parse(File.read("values.json")).each do |value|
  res = client.post("/packets", input: value.to_json, "CONTENT_TYPE" => "application/json")
  abort "input #{value.inspect} returned #{res.status} #{res.body}" unless res.status == 200 && res.body == [[value], [value], [value]].to_json
end`))
}
