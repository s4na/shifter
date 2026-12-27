package params

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"strings"
)

//go:embed filter.go.txt
var runtime string

// Generate emits literal declarations so params.json is never loaded at runtime.
func Generate(r Report, partial bool) (map[string][]byte, error) {
	if len(r.Filters) == 0 {
		return nil, fmt.Errorf("変換できる入力フィルターがありません")
	}
	if !partial && len(r.Issues) > 0 {
		return nil, fmt.Errorf("要確認の箇所が %d 件あります。出力先を省略して内容を確認してください", len(r.Issues))
	}
	var b strings.Builder
	b.WriteString(runtime)
	b.WriteString("\nvar filters = map[string]filter{\n")
	seen := map[string]bool{}
	for _, f := range r.Filters {
		if f.Name == "" || seen[f.Name] {
			return nil, fmt.Errorf("missing or duplicate filter name")
		}
		seen[f.Name] = true
		if f.Mode != "expect" && f.Mode != "permit" && f.Mode != "require_permit" || (f.Mode == "require_permit") != (f.Root != "") {
			return nil, fmt.Errorf("invalid parameter filter")
		}
		fmt.Fprintf(&b, "%q:{mode:%q,root:%q,fields:", f.Name, f.Mode, f.Root)
		if err := writeFields(&b, f.Fields); err != nil {
			return nil, err
		}
		b.WriteString("},\n")
	}
	b.WriteString("}\n")
	src, err := format.Source([]byte(b.String()))
	if err != nil {
		return nil, err
	}
	report, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"params.go": src, "params.json": append(report, '\n')}, nil
}

func writeFields(b *strings.Builder, fields []Field) error {
	if len(fields) == 0 {
		return fmt.Errorf("missing parameter fields")
	}
	seen := map[string]bool{}
	b.WriteString("[]field{")
	for _, f := range fields {
		if f.Key == "" || seen[f.Key] {
			return fmt.Errorf("missing or duplicate parameter key")
		}
		seen[f.Key] = true
		fmt.Fprintf(b, "{key:%q,kind:%q", f.Key, f.Kind)
		switch f.Kind {
		case "scalar", "scalars":
			if len(f.Fields) != 0 {
				return fmt.Errorf("unexpected nested fields")
			}
		case "object", "objects":
			b.WriteString(",fields:")
			if err := writeFields(b, f.Fields); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported field kind")
		}
		b.WriteString("},")
	}
	b.WriteString("}")
	return nil
}
