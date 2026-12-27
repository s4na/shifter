package stdlib

import (
	"bytes"
	_ "embed"
	"fmt"
	"sync"
	"unicode"
)

//go:embed text.rb
var text []byte

// EqualFold compares Unicode simple folds, which can differ from Ruby's
// full case folding even when both hosts use the same Unicode version.
// Encode runs that map to the same offset using the generator's Go tables.
var textHelpers = sync.OnceValue(func() []byte {
	var table bytes.Buffer
	var start, last, stride, delta rune
	flush := func() {
		if delta != 0 {
			fmt.Fprintf(&table, "    [%d, %d, %d, %d],\n", start, last, stride, delta)
		}
	}
	for r := rune(0); r <= unicode.MaxRune; r++ {
		minimum := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			minimum = min(minimum, next)
		}
		if minimum == r {
			continue
		}
		// Adjacent upper/lower pairs often form a run with stride two.
		if delta == minimum-r && start == last {
			stride = r - last
		}
		if delta != minimum-r || last+stride != r {
			flush()
			start, stride, delta = r, 1, minimum-r
		}
		last = r
	}
	flush()
	return bytes.Replace(text, []byte("    # simple fold ranges\n"), table.Bytes(), 1)
})
