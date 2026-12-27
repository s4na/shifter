// Command modcheck reports module boundaries or checks them against a Git base.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/s4na/shifter/internal/modcheck"
)

func report(w io.Writer, r modcheck.Report) error {
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "MODULE\tLINES\tINCL\tDEFS\tGROUPS\tOUT\tIN")
	for _, m := range r.Modules {
		fmt.Fprintf(table, "%s\t%d\t%d\t%d\t%d\t%d\t%d\n", m.Name, m.Lines, m.WithEmbedded, m.Definitions, m.Groups, len(m.Imports), len(m.ImportedBy))
	}
	if err := table.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(w, "%d modules, %d files, %d cyclic edges\n", len(r.Modules), len(r.Files), len(r.Cycles))
	for _, issue := range modcheck.DefaultLimits().Check(modcheck.Report{}, r) {
		fmt.Fprintln(w, issue)
	}
	return nil
}

func run(w io.Writer, base string, jsonOutput bool) (bool, error) {
	files, err := workingFiles()
	if err != nil {
		return false, err
	}
	current, err := modcheck.Inspect(files)
	if err != nil {
		return false, err
	}
	if base == "" {
		if jsonOutput {
			return true, json.NewEncoder(w).Encode(current)
		}
		return true, report(w, current)
	}
	before, err := baseFiles(base)
	if err != nil {
		return false, err
	}
	previous, err := modcheck.Inspect(before)
	if err != nil {
		return false, err
	}
	issues := modcheck.DefaultLimits().Check(previous, current)
	fmt.Fprintf(w, "Checked %d modules against %s. Found %d regressions.\n", len(current.Modules), base, len(issues))
	for _, issue := range issues {
		fmt.Fprintln(w, issue)
	}
	return len(issues) == 0, nil
}

func main() {
	focus := flag.String("focus", "", "show a module, its sources and neighbors")
	base := flag.String("base", "", "check against the merge base with this revision")
	asJSON := flag.Bool("json", false, "show the full report as JSON")
	flag.Parse()
	hasBase := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "base" {
			hasBase = true
		}
	})
	if flag.NArg() != 0 || hasBase && (*asJSON || *base == "" || *focus != "") {
		flag.Usage()
		os.Exit(2)
	}
	if *focus != "" {
		if err := showFocus(os.Stdout, *focus, *asJSON); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
	ok, err := run(os.Stdout, *base, *asJSON)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if !ok {
		os.Exit(1)
	}
}
