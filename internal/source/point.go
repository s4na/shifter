package source

import (
	"go/token"
	"strconv"
	"strings"
)

// Point maps a recorded file:line:byte-column back into the same parse.
// Flow hooks use physical coordinates, independent of //line directives.
func Point(file *token.File, at string) token.Pos {
	coords, ok := strings.CutPrefix(at, file.Name()+":")
	if !ok {
		return token.NoPos
	}
	line, col, ok := strings.Cut(coords, ":")
	i, e := strconv.Atoi(line)
	j, f := strconv.Atoi(col)
	if !ok || e != nil || f != nil || i < 1 || i > file.LineCount() || j < 1 {
		return token.NoPos
	}
	start := file.LineStart(i)
	width := int(file.Pos(file.Size())-start) + 1
	if i < file.LineCount() {
		width = int(file.LineStart(i+1) - start)
	}
	if j > width {
		return token.NoPos
	}
	return start + token.Pos(j-1)
}
