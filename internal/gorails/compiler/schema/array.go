package schema

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

const maxArraySlots = 4096

func FixedArray(typ string) bool {
	return strings.HasPrefix(typ, "[") && !strings.HasPrefix(typ, "[]")
}

// Use plain decimal sizes and keys. A leading zero may imply octal.
func decimal(node ast.Expr) (int, bool) {
	lit, ok := ast.Unparen(node).(*ast.BasicLit)
	if !ok || lit.Kind != token.INT || (len(lit.Value) > 1 && lit.Value[0] == '0') {
		return 0, false
	}
	n, err := strconv.ParseUint(lit.Value, 10, 16)
	return int(n), err == nil
}

// ArrayType limits the fully expanded value, including named element types.
// A slice or pointer takes a single slot, regardless of the referenced data.
func (t Table) ArrayType(size ast.Expr, element string) string {
	if size == nil {
		return "[]" + element
	}
	n, ok := decimal(size)
	if !ok || n > maxArraySlots {
		return ""
	}
	typ := "[" + strconv.Itoa(n) + "]" + element
	if t.slots(typ, 0) > maxArraySlots {
		return ""
	}
	return typ
}

func (t Table) slots(typ string, depth int) int {
	kind, err := t.Underlying(typ)
	if err != nil || depth > 32 {
		return maxArraySlots + 1
	}
	if FixedArray(kind) {
		length, item, _ := strings.Cut(kind[1:], "]")
		size, err := strconv.Atoi(length)
		if err != nil || size < 0 || size > maxArraySlots {
			return maxArraySlots + 1
		}
		cost := t.slots(item, depth+1)
		if cost > maxArraySlots || cost > maxArraySlots/max(1, size) {
			return maxArraySlots + 1
		}
		return max(1, size*cost)
	}
	weight := 0
	if row := t[kind]; row != nil {
		for _, field := range row.fields {
			weight += t.slots(field.typ, depth+1)
			if weight > maxArraySlots {
				return maxArraySlots + 1
			}
		}
	}
	return max(1, weight)
}

// Fixed array literals may leave gaps, but each index must be distinct
// and in bounds. An unkeyed element follows the preceding index.
func ValidIndices(kind string, lit *ast.CompositeLit) bool {
	if !FixedArray(kind) {
		return true
	}
	length, _, _ := strings.Cut(kind[1:], "]")
	size, err := strconv.Atoi(length)
	if err != nil || len(lit.Elts) > size {
		return false
	}
	seen := map[int]bool{}
	next := 0
	for _, item := range lit.Elts {
		if pair, keyed := item.(*ast.KeyValueExpr); keyed {
			i, ok := decimal(pair.Key)
			if !ok {
				return false
			}
			next = i
		}
		if next >= size || seen[next] {
			return false
		}
		seen[next] = true
		next++
	}
	return true
}
