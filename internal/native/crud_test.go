package native

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestNativeCRUD(t *testing.T) {
	files, err := ToGo("../../testdata/native-crud")
	if err != nil {
		t.Fatal(err)
	}
	for name, dest := range map[string]string{"crud.json": "crud.json", "crud.go.txt": "crud_test.go"} {
		files[dest], err = os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
	}
	check, err := filepath.Abs("testdata/crud.rb")
	if err != nil {
		t.Fatal(err)
	}
	runFixture(t, files, exec.CommandContext(t.Context(), "ruby", check))
}
