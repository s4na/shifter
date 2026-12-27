// Package catalog collects static Rails data and view reports before matching actions.
package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"github.com/s4na/shifter/internal/params"
	"github.com/s4na/shifter/internal/queries"
	"github.com/s4na/shifter/internal/records"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/source"
)

const Schema = "db/schema.rb"

func Collect(root string, registered routes.Report) (Input, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return Input{}, err
	}
	defer dir.Close()
	in := Input{Routes: registered}

	if src, err := source.OptionalFile(dir, Schema); err != nil {
		return Input{}, err
	} else if src != nil {
		in.Records, err = records.Rails(src)
		if err != nil {
			return Input{}, err
		}
	}
	if info, err := dir.Lstat("app/models"); err == nil && info.IsDir() {
		in.Queries, err = queries.Rails(root)
		if err != nil {
			return Input{}, err
		}
	} else if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return Input{}, fmt.Errorf("expected a directory at app/models")
	}
	for _, r := range in.Routes.Routes {
		if r.Method == "POST" || r.Method == "PUT" || r.Method == "PATCH" || r.Method == "DELETE" {
			_, oneErr := dir.Lstat("controller.rb")
			_, manyErr := dir.Lstat("app/controllers")
			if errors.Is(oneErr, fs.ErrNotExist) && errors.Is(manyErr, fs.ErrNotExist) {
				break
			}
			in.Params, err = params.Rails(root)
			if err != nil {
				return Input{}, err
			}
			break
		}
	}
	in.Templates, err = templates(root, dir)
	if err != nil {
		return Input{}, err
	}
	return in, nil
}
