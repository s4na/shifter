package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/s4na/shifter/internal/modcheck"
)

func showFocus(w io.Writer, name string, asJSON bool) error {
	files, err := workingFiles()
	if err != nil {
		return err
	}
	result, err := modcheck.Inspect(files)
	if err != nil {
		return err
	}
	f, err := result.Focus(name)
	if err != nil {
		return err
	}
	if asJSON {
		return json.NewEncoder(w).Encode(f)
	}
	fmt.Fprintf(w, "%s: lines=%d including_embedded=%d definitions=%d groups=%d\n", name, f.Lines, f.WithEmbedded, f.Definitions, f.Groups)
	for _, path := range f.Sources {
		fmt.Fprintf(w, "  %5d  %s\n", f.Files[path], path)
	}
	for _, path := range f.Embedded {
		fmt.Fprintf(w, "  %5d  %s (embedded)\n", f.Files[path], path)
	}
	for _, side := range []struct {
		label       string
		direct, all []string
	}{
		{"Dependencies", f.Imports, f.Dependencies},
		{"Callers", f.ImportedBy, f.Dependents},
	} {
		fmt.Fprintf(w, "%s: %d direct, %d reachable in report\n", side.label, len(side.direct), len(side.all))
		for _, m := range side.direct {
			fmt.Fprintf(w, "  %s\n", m)
		}
	}
	return nil
}
