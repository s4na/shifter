package routes

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"strings"
)

//go:embed router.go.txt
var goRouter []byte

//go:embed router.rb.txt
var railsRouter []byte

func Inspect(direction, root string) (Report, error) {
	var source Report
	var err error
	switch direction {
	case "to-go":
		source, err = Rails(root)
	case "to-rails":
		source, err = Go(root)
	default:
		return Report{}, fmt.Errorf("to-go または to-rails を指定してください")
	}
	if err != nil {
		return Report{}, err
	}
	out := Report{Routes: []Route{}, Issues: append([]Issue{}, source.Issues...)}
	for _, r := range source.Routes {
		if !portable(r) {
			out.Issues = append(out.Issues, Issue{File: r.File, Line: r.Line, Reason: "unsupported method or path for target router"})
			continue
		}
		out.Routes = append(out.Routes, r)
	}
	return out, nil
}

func Generate(direction string, report Report, partial bool) (map[string][]byte, error) {
	if len(report.Routes) == 0 {
		return nil, fmt.Errorf("変換できるルートがありません")
	}
	if len(report.Issues) > 0 && !partial {
		return nil, fmt.Errorf("未対応の宣言が %d 件あります。出力先を省略して内容を確認してください", len(report.Issues))
	}
	manifest, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{"routes.json": append(manifest, '\n')}
	switch direction {
	case "to-go":
		code, err := emitGoRoutes(report.Routes)
		if err != nil {
			return nil, err
		}
		files["router.go"] = code
	case "to-rails":
		files["config/routes.rb"] = railsSource(report.Routes)
	default:
		return nil, fmt.Errorf("unknown direction")
	}
	return files, nil
}

// Emit literal registrations so the destination can be inspected with ordinary
// language tooling. The JSON report is for review and is never loaded at boot.
func emitGoRoutes(routes []Route) ([]byte, error) {
	var out strings.Builder
	for _, r := range routes {
		parts := strings.Split(r.Path, "/")
		for i, p := range parts {
			if strings.HasPrefix(p, ":") {
				parts[i] = "{" + p[1:] + "}"
			} else if strings.HasPrefix(p, "*") {
				parts[i] = "{" + p[1:] + "...}"
			}
		}
		if r.Path == "/" {
			parts[1] = "{$}"
		}
		pattern := r.Method + " " + strings.Join(parts, "/")
		fmt.Fprintf(&out, "mux.Handle(%q, bind(Route{Method:%q, Path:%q, Target:%q, File:%q, Line:%d}))\n",
			pattern, r.Method, r.Path, r.Target, r.File, r.Line)
	}
	return format.Source([]byte(strings.Replace(string(goRouter), "// registrations", out.String(), 1)))
}

// Escape interpolation in double-quoted Ruby strings, including in source filenames.
func rubyString(s string) string {
	data, _ := json.Marshal(s)
	return strings.ReplaceAll(string(data), "#", "\\#")
}

func railsSource(routes []Route) []byte {
	var out strings.Builder
	out.Write(railsRouter)
	for _, r := range routes {
		verb := strings.ToLower(r.Method)
		via := ""
		if verb == "head" {
			verb, via = "match", ", via: :head"
		}
		fmt.Fprintf(&out, "  %s %s%s, to: bind.call(%s, %s, %s, %s, %d), format: false",
			verb, rubyString(r.Path), via, rubyString(r.Method),
			rubyString(r.Path), rubyString(r.Target), rubyString(r.File), r.Line)
		// A dot within a Go wildcard belongs to the value, not a format suffix.
		var constraints []string
		for _, part := range strings.Split(r.Path, "/") {
			if strings.HasPrefix(part, ":") {
				constraints = append(constraints, part[1:]+": %r{[^/]+}")
			}
		}
		if len(constraints) > 0 {
			fmt.Fprintf(&out, ", constraints: { %s }", strings.Join(constraints, ", "))
		}
		out.WriteByte('\n')
	}
	out.WriteString("end\n")
	return []byte(out.String())
}
