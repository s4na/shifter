package queries

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/source/ruby"
)

//go:embed rails.rb
var scopesParser string

// Rails parses model declarations without loading the application or a database.
func Rails(root string) (Report, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Report{}, err
	}
	defer dir.Close()
	files, err := (ruby.Scan{Suffix: ".rb"}).Read(dir, "app/models")
	if err != nil {
		return Report{}, err
	}
	columns, err := schemaTypes(dir)
	if err != nil {
		return Report{}, err
	}
	return ruby.Parse[Report]("Rails scope analysis", scopesParser, []any{files, columns})
}

// Only a statically recognized schema can justify emitting a typed literal.
// Without a dump we can still compile ordering and caller-supplied binds.
func schemaTypes(dir *os.Root) (map[string]map[string]string, error) {
	columns := map[string]map[string]string{}
	const path = "db/schema.rb"
	info, err := dir.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return columns, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file: %s", path)
	}
	data, err := dir.ReadFile(path)
	if err != nil {
		return nil, err
	}
	schema, err := records.Rails(data)
	if err != nil {
		return nil, err
	}
	for _, table := range schema.Tables {
		kinds := map[string]string{}
		for _, col := range table.Columns {
			kinds[col.Name] = col.Kind
		}
		columns[table.Name] = kinds
	}
	return columns, nil
}
