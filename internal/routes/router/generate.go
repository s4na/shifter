// Package router converts source registrations and verifies generated routers.
package router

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

	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/routes/discovery"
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
	Styles, Actions, Prefixes, Extensions, Alternatives, Digits, EmptyTail bool
}

// Source selects a Rails environment for original sources only.
type Source struct{ Production bool }

// Inspect selects either explicit table discovery or a reversible route registry.
func Inspect(direction, root, table string) (routes.Report, error) {
	return Source{}.Inspect(direction, root, table)
}

func (s Source) Inspect(direction, root, table string) (routes.Report, error) {
	if table != "" {
		if direction != "to-rails" || s.Production {
			return routes.Report{}, fmt.Errorf("route tables require Go input")
		}
		return discovery.GoTable(root, table)
	}
	registry, err := s.Registry(direction, root)
	return registry.Report, err
}

func InspectRegistry(direction, root string) (routes.Registry, error) {
	return Source{}.Registry(direction, root)
}

func (s Source) Registry(direction, root string) (routes.Registry, error) {
	if s.Production && direction != "to-go" {
		return routes.Registry{}, fmt.Errorf("--production requires Rails input")
	}
	if direction != "to-go" && direction != "to-rails" {
		return routes.Registry{}, fmt.Errorf("to-go または to-rails を指定してください")
	}
	prev, generated, err := generatedRoutes(direction, root)
	if generated && s.Production {
		return routes.Registry{}, fmt.Errorf("--production requires original Rails routes")
	}
	if generated || err != nil {
		return routes.Registry{Report: prev}, err
	}
	var source routes.Registry
	if direction == "to-go" {
		source, err = discovery.RailsRoutes(root, s.Production)
	} else {
		source.Report, err = discovery.Go(root)
	}
	if err != nil {
		return routes.Registry{}, err
	}
	out := routes.Registry{Report: routes.Report{Production: source.Production, Routes: []routes.Route{}, Issues: append([]routes.Issue{}, source.Issues...)}, NamedPaths: source.NamedPaths, Rack: source.Rack}
	for _, r := range source.Routes {
		if !r.Portable() {
			out.Issues = append(out.Issues, routes.Issue{File: r.File, Line: r.Line, Reason: "unsupported method or path for target router"})
			continue
		}
		out.Routes = append(out.Routes, r)
	}
	return out, nil
}

func Generate(direction string, report routes.Report, partial bool) (map[string][]byte, error) {
	if len(report.Routes) == 0 {
		return nil, fmt.Errorf("変換できるルートがありません")
	}
	if len(report.Issues) > 0 && !partial {
		return nil, fmt.Errorf("未対応の宣言が %d 件あります。出力先を省略して内容を確認してください", len(report.Issues))
	}
	if err := report.Validate(); err != nil {
		return nil, err
	}
	if report.Issues == nil {
		report.Issues = []routes.Issue{}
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
func emitGoRoutes(entries []routes.Route) ([]byte, error) {
	var out strings.Builder
	var useDefaults bool
	options := routerFeatures{
		Styles:       slices.ContainsFunc(entries, func(r routes.Route) bool { return r.PathStyle != "" }),
		Extensions:   slices.ContainsFunc(entries, func(r routes.Route) bool { return r.Extension != "" || len(r.Extensions) > 0 }),
		Alternatives: slices.ContainsFunc(entries, func(r routes.Route) bool { return len(r.Extensions) > 0 }),
	}
	for _, r := range entries {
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
			value := r.Extension
			if len(r.Extensions) > 0 {
				value = strings.Join(r.Extensions, "|")
			}
			fmt.Fprintf(&out, "mux.extension = %q\n", value)
		}
		if r.EmptyTail {
			options.EmptyTail = true
			out.WriteString("mux.emptyTail = true\n")
		}
		if len(r.Digits) > 0 {
			options.Digits = true
			fmt.Fprintf(&out, "mux.digits = %#v\n", r.Digits)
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

func railsSource(entries []routes.Route) ([]byte, error) {
	var out strings.Builder
	actions := slices.ContainsFunc(entries, func(r routes.Route) bool { return r.Action != "" })
	if err := railsRouter.Execute(&out, actions); err != nil {
		return nil, err
	}
	for _, r := range entries {
		verb := strings.ToLower(r.Method)
		via := ""
		// The options shorthand disables the optional suffix. The match
		// macro preserves it when the source explicitly registered OPTIONS.
		if verb == "head" || verb == "options" && r.PathStyle == routes.RailsFormat {
			verb, via = "match", ", via: :"+verb
		}
		extra := ""
		if r.Action != "" {
			extra = ", " + rubyString(r.Action)
		}
		path := r.Path
		if r.EmptyTail {
			path = "/(" + path[1:] + ")"
		}
		fmt.Fprintf(&out, "  %s %s%s, to: bind.call(%s, %s, %s, %s, %d%s)",
			verb, rubyString(path), via, rubyString(r.Method),
			rubyString(r.Path), rubyString(r.Target), rubyString(r.File), r.Line, extra)
		if r.PathStyle != routes.RailsFormat {
			out.WriteString(", format: false")
		}
		if r.EmptyTail {
			fmt.Fprintf(&out, ", defaults: { %s: \"\" }", r.Path[2:])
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
		for _, key := range r.Digits {
			constraints = append(constraints, key+": /[0-9]+/")
		}
		if r.Extension != "" {
			constraints = append(constraints, "format: "+rubyString(r.Extension))
		} else if len(r.Extensions) != 0 {
			// Validate has restricted each term to a literal ASCII word.
			constraints = append(constraints, "format: /"+strings.Join(r.Extensions, "|")+"/")
		}
		for _, part := range strings.Split(r.Path, "/") {
			if (r.PathStyle == "" || r.PathStyle == routes.GoSegment) && strings.HasPrefix(part, ":") {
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
