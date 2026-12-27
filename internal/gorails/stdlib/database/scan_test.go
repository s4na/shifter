package database

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/s4na/shifter/internal/gorails/values"
)

func TestPointerScanAndBind(t *testing.T) {
	dir := t.TempDir()
	files := Files()
	maps.Copy(files, values.Files())
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "ruby", "-r./values", "-r./database", "-r./scan", "-e", `
class ShiftedProgram
  def check
    @types = {"Score" => "int8"}
    slot = new_reference("*int")
    raise if scan_columns(["7"], [slot])
    p = deref(slot)
    raise unless p.is_a?(Ref) && p.type == "int" && deref(p) == 7
    p.write.call(9)
    raise unless sql_parameter(p) == 9 && sql_parameter(slot) == 9
    raise if scan_columns([2], [slot])
    raise unless deref(p) == 9 && deref(deref(slot)) == 2
    raise if scan_columns([nil], [slot])
    raise unless deref(slot).nil? && sql_parameter(slot).nil?

    pair = new_reference("**Score")
    flag = new_reference("*sql.NullBool")
    rows = SQLRows.new
    rows.current = ["-3", 1]
    raise if cursor_call(rows, "Scan", [pair, flag])
    raise unless deref(deref(pair)).type == "Score" && sql_parameter(pair) == -3
    raise unless deref(flag).type == "sql.NullBool" && sql_parameter(flag) == 1
    saved = deref(pair)
    raise unless scan_columns([128], [pair]).equal?(SQL_FAILURE)
    raise unless sql_parameter(saved) == -3 && sql_parameter(pair) == 0
    raise if scan_columns([nil, nil], [pair, flag])
    raise unless deref(pair).nil? && deref(flag).nil?
  end
end
ShiftedProgram.new.check
`)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
}
