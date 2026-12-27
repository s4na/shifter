package routes

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"maps"
	"slices"
	"strings"
	"text/template"
)

//go:embed router.go.txt
var goRouterSource string

var goRouter = template.Must(template.New("router").Parse(goRouterSource))

//go:embed defaults.go.txt
var goDefaults string

//go:embed router.rb.txt
var railsRouter []byte

func Inspect(direction, root string) (Report, error) {
	if direction != "to-go" && direction != "to-rails" {
		return Report{}, fmt.Errorf("to-go または to-rails を指定してください")
	}
	source, generated, err := generatedRoutes(direction, root)
	if generated || err != nil {
		return source, err
	}
	if direction == "to-go" {
		source, err = Rails(root)
	} else {
		source, err = Go(root)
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
	if err := validateReport(report); err != nil {
		return nil, err
	}
	if report.Issues == nil {
		report.Issues = []Issue{}
	}
	manifest, err := json.MarshalIndent(routeManifest{routerFormat, report}, "", "  ")
	if err != nil {
		return nil, err
	}
	manifest = append(manifest, '\n')
	files := map[string][]byte{"routes.json": manifest}
	digest := sha256.Sum256(manifest)
	switch direction {
	case "to-go":
		code, err := emitGoRoutes(report.Routes)
		if err != nil {
			return nil, err
		}
		files["router.go"] = fmt.Appendf(code, "// routes.json SHA-256: %x\n", digest)
	case "to-rails":
		files["config/routes.rb"] = fmt.Appendf(railsSource(report.Routes), "# routes.json SHA-256: %x\n", digest)
	default:
		return nil, fmt.Errorf("unknown direction")
	}
	return files, nil
}

// Emit literal registrations so the destination can be inspected with ordinary
// language tooling. The JSON report is for review and is never loaded at boot.
func emitGoRoutes(routes []Route) ([]byte, error) {
	var out strings.Builder
	var useDefaults bool
	useStyles := slices.ContainsFunc(routes, func(r Route) bool { return r.PathStyle != "" })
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
		handler := fmt.Sprintf("bind(Route{Method:%q, Path:%q, Target:%q, File:%q, Line:%d})",
			r.Method, r.Path, r.Target, r.File, r.Line)
		if len(r.Defaults) > 0 {
			useDefaults = true
			values := make(map[string]string)
			for key, d := range r.Defaults {
				values[key] = d.Value
			}
			handler = fmt.Sprintf("withDefaults(%s, %#v)", handler, values)
		}
		if useStyles {
			fmt.Fprintf(&out, "mux.style = %q\n", r.PathStyle)
		}
		fmt.Fprintf(&out, "mux.Handle(%q, %s)\n", pattern, handler)
	}
	// Preserve the literal two-argument Handle calls used in route inventories.
	// Bind the style immediately before each call, in declaration order.
	var buf bytes.Buffer
	if err := goRouter.Execute(&buf, useStyles); err != nil {
		return nil, err
	}
	source := buf.String()
	// Preserve byte-for-byte verification of routers without defaults.
	if useDefaults {
		source += goDefaults
	}
	return format.Source([]byte(strings.Replace(source, "// registrations", out.String(), 1)))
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
		fmt.Fprintf(&out, "  %s %s%s, to: bind.call(%s, %s, %s, %s, %d)",
			verb, rubyString(r.Path), via, rubyString(r.Method),
			rubyString(r.Path), rubyString(r.Target), rubyString(r.File), r.Line)
		if r.PathStyle != railsFormat {
			out.WriteString(", format: false")
		}
		if len(r.Defaults) > 0 {
			var pairs []string
			for _, key := range slices.Sorted(maps.Keys(r.Defaults)) {
				d := r.Defaults[key]
				value := rubyString(d.Value)
				if d.Symbol {
					value = ":" + d.Value
				}
				pairs = append(pairs, key+": "+value)
			}
			fmt.Fprintf(&out, ", defaults: { %s }", strings.Join(pairs, ", "))
		}
		// A dot within a Go wildcard belongs to the value, not a format suffix.
		var constraints []string
		for _, part := range strings.Split(r.Path, "/") {
			if (r.PathStyle == "" || r.PathStyle == goSegment) && strings.HasPrefix(part, ":") {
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
