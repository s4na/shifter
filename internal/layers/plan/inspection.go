// Package plan describes a reviewed conversion independently of its source language.
package plan

type Inspection struct {
	Report        any
	Count, Issues int
	Note          string
	Generate      func(bool) (map[string][]byte, error)
}

func New(report any, count, issues int, note string, generate func(bool) (map[string][]byte, error)) Inspection {
	return Inspection{Report: report, Count: count, Issues: issues, Note: note, Generate: generate}
}
