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
var railsRouterSource string

var railsRouter = template.Must(template.New("routes").Parse(railsRouterSource))

type routerFeatures struct {
	Styles, Actions, Prefixes, Extensions bool
}

func Inspect(direction, root string) (Report, error) {
	registry, err := InspectRegistry(direction, root)
	return registry.Report, err
}

// Registry keeps outbound Rails helpers out of the inbound router manifest.
// Only partial application plans need them, never router round trips.
type Registry struct {
	Report
	NamedPaths map[string]string `json:"named_paths,omitempty"`
}

func InspectRegistry(direction, root string) (Registry, error) {
	if direction != "to-go" && direction != "to-rails" {
		return Registry{}, fmt.Errorf("to-go または to-rails を指定してください")
	}
	prev, generated, err := generatedRoutes(direction, root)
	if generated || err != nil {
		return Registry{Report: prev}, err
	}
	var source Registry
	if direction == "to-go" {
		source, err = railsRegistry(root)
	} else {
		source.Report, err = Go(root)
	}
	if err != nil {
		return Registry{}, err
	}
	out := Registry{Report: Report{Routes: []Route{}, Issues: append([]Issue{}, source.Issues...)}, NamedPaths: source.NamedPaths}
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
		code, err := railsSource(report.Routes)
		if err != nil {
			return nil, err
		}
		files["config/routes.rb"] = fmt.Appendf(code, "# routes.json SHA-256: %x\n", digest)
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
	options := routerFeatures{
		Styles:     slices.ContainsFunc(routes, func(r Route) bool { return r.PathStyle != "" }),
		Extensions: slices.ContainsFunc(routes, func(r Route) bool { return r.Extension != "" }),
	}
	for _, r := range routes {
		parts := strings.Split(r.Path, "/")
		for i, p := range parts {
			if prefix, key, found := strings.Cut(p, ":"); found {
				options.Prefixes = options.Prefixes || prefix != ""
				parts[i] = prefix + "{" + key + "}"
			} else if strings.HasPrefix(p, "*") {
				parts[i] = "{" + p[1:] + "...}"
			}
		}
		if r.Path == "/" {
			parts[1] = "{$}"
		}
		pattern := r.Method + " " + strings.Join(parts, "/")
		extra := ""
		if r.Action != "" {
			options.Actions = true
			extra = fmt.Sprintf(",Action:%q", r.Action)
		}
		handler := fmt.Sprintf("bind(Route{Method:%q, Path:%q, Target:%q, File:%q, Line:%d%s})",
			r.Method, r.Path, r.Target, r.File, r.Line, extra)
		if len(r.Defaults) > 0 {
			useDefaults = true
			values := make(map[string]string)
			for key, d := range r.Defaults {
				values[key] = d.Value
			}
			handler = fmt.Sprintf("withDefaults(%s, %#v)", handler, values)
		}
		if options.Styles {
			fmt.Fprintf(&out, "mux.style = %q\n", r.PathStyle)
		}
		if options.Extensions {
			fmt.Fprintf(&out, "mux.extension = %q\n", r.Extension)
		}
		fmt.Fprintf(&out, "mux.Handle(%q, %s)\n", pattern, handler)
	}
	// Preserve the literal two-argument Handle calls used in route inventories.
	// Bind the style immediately before each call, in declaration order.
	var buf bytes.Buffer
	if err := goRouter.Execute(&buf, options); err != nil {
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

func railsSource(routes []Route) ([]byte, error) {
	var out strings.Builder
	actions := slices.ContainsFunc(routes, func(r Route) bool { return r.Action != "" })
	if err := railsRouter.Execute(&out, actions); err != nil {
		return nil, err
	}
	for _, r := range routes {
		verb := strings.ToLower(r.Method)
		via := ""
		// The options shorthand disables the optional suffix. The match
		// macro preserves it when the source explicitly registered OPTIONS.
		if verb == "head" || verb == "options" && r.PathStyle == railsFormat {
			verb, via = "match", ", via: :"+verb
		}
		extra := ""
		if r.Action != "" {
			extra = ", " + rubyString(r.Action)
		}
		fmt.Fprintf(&out, "  %s %s%s, to: bind.call(%s, %s, %s, %s, %d%s)",
			verb, rubyString(r.Path), via, rubyString(r.Method),
			rubyString(r.Path), rubyString(r.Target), rubyString(r.File), r.Line, extra)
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
		if r.Extension != "" {
			constraints = append(constraints, "format: "+rubyString(r.Extension))
		}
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
	return []byte(out.String()), nil
}
