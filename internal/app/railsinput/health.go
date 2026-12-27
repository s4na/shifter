package railsinput

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/app/endpoint"
	"github.com/s4na/shifter/internal/routes"
	"github.com/s4na/shifter/internal/source"
	"github.com/s4na/shifter/internal/source/ruby"
)

type frameworkEvidence struct {
	// A key identifies a health registration even if its route is unsupported.
	Routes  map[int]string    `json:"routes"`
	Sources map[string]string `json:"sources"`
	Locked  bool              `json:"locked"`
}

// Redirect responses and the health controller both depend on the locked
// framework version. Only health checks require the additional source scan.
func frameworkInputs(dir *os.Root, registered []routes.Route, files map[string]string) (*frameworkEvidence, error) {
	checks := map[int]string{}
	hasRedirect := false
	for i, r := range registered {
		if strings.HasPrefix(r.Target, "redirect:") {
			hasRedirect = true
		}
		if r.Target != endpoint.HealthTarget {
			continue
		}
		checks[i] = ""
		e := endpoint.Spec{Kind: endpoint.RailsHealth, Status: 200, Route: r}
		if err := e.Validate(); err != nil {
			checks[i] = err.Error()
		}
	}
	if len(checks) == 0 && !hasRedirect {
		return nil, nil
	}
	info := &frameworkEvidence{Routes: checks}
	lock, err := source.OptionalFile(dir, "Gemfile.lock")
	if err != nil || !lockedFramework(lock) {
		return info, err
	}
	info.Locked = true
	if len(checks) == 0 {
		return info, nil
	}
	scan := ruby.Scan{Suffix: ".rb", Optional: true, Skip: files}
	info.Sources, err = scan.Read(dir, "app", "config", "lib")
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"config.ru", "Gemfile"} {
		b, err := source.OptionalFile(dir, name)
		if err != nil {
			return nil, err
		}
		if !utf8.Valid(b) {
			return nil, fmt.Errorf("expected UTF-8: %s", name)
		}
		if b != nil {
			info.Sources[name] = string(b)
		}
	}
	return info, nil
}

var lockedHealthGem = regexp.MustCompile(`^    (actionpack|railties) \(([^)]+)\)$`)

// Earlier 8.1 releases vary on different headers. A development version
// alone cannot identify the implementation of the framework action.
func supportedFramework(section, remote, revision, version string) bool {
	if section == "GEM" {
		return remote == "https://rubygems.org/" && revision == "" && version == "8.1.4.1"
	}
	return section == "GIT" && remote == "https://github.com/rails/rails.git" && version == "8.2.0.alpha" &&
		(revision == "439aad5ac9b0af1c24ef0aa0ff05b0d07c9da9a7" || revision == "d5f2c95af82607facca78bcec158bf82241673d4")
}

// Inspect locked specs, not the Ruby dependency declarations or Bundler hooks.
func lockedFramework(lock []byte) bool {
	var section, remote, revision string
	var specs bool
	versions := map[string]string{}
	for line := range strings.Lines(string(lock)) {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case !strings.HasPrefix(line, " "):
			section, remote, revision, specs = line, "", "", false
		case strings.HasPrefix(line, "  remote: "):
			remote += strings.TrimPrefix(line, "  remote: ")
		case strings.HasPrefix(line, "  revision: "):
			revision += strings.TrimPrefix(line, "  revision: ")
		case line == "  specs:":
			specs = true
		default:
			match := lockedHealthGem.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			if !specs || versions[match[1]] != "" || !supportedFramework(section, remote, revision, match[2]) {
				return false
			}
			versions[match[1]] = match[2] + revision
		}
	}
	return len(versions) == 2 && versions["railties"] == versions["actionpack"]
}
