package source

import (
	"go/token"
	"testing"
)

func TestPointUsesPhysicalByteOffsets(t *testing.T) {
	set := token.NewFileSet()
	src := []byte("例\nx")
	file := set.AddFile("unit:a.go", -1, len(src))
	file.SetLinesForContent(src)
	for col, want := range map[string]int{"1:1": 0, "1:4": 3, "2:1": 4, "2:2": 5} {
		if got := Point(file, "unit:a.go:"+col); got != file.Pos(want) {
			t.Fatal(col, got)
		}
	}
	for _, at := range []string{"unit:a.go:1:5", "unit:a.go:2:3", "unit:a.go:3:1", "other.go:1:1", "unit:a.go:1:0", "unit:a.go:abc:1"} {
		if Point(file, at).IsValid() {
			t.Fatal(at)
		}
	}
}
