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
)

type healthEvidence struct {
	// A key identifies a health registration even if its route is unsupported.
	Routes  map[int]string    `json:"routes"`
	Sources map[string]string `json:"sources"`
	Locked  bool              `json:"locked"`
}

// The framework controller has no source file in a normal application.
// Read the additional evidence only when a route actually refers to it.
func healthInputs(dir *os.Root, registered []routes.Route, files map[string]string) (*healthEvidence, error) {
	checks := map[int]string{}
	for i, r := range registered {
		if r.Target != endpoint.HealthTarget {
			continue
		}
		checks[i] = ""
		e := endpoint.Spec{Kind: endpoint.RailsHealth, Status: 200, Route: r}
		if err := e.Validate(); err != nil {
			checks[i] = err.Error()
		}
	}
	if len(checks) == 0 {
		return nil, nil
	}
	info := &healthEvidence{Routes: checks}
	lock, err := source.OptionalFile(dir, "Gemfile.lock")
	if err != nil || !supportsHealth(lock) {
		return info, err
	}
	info.Locked = true
	info.Sources, err = rubyFiles(dir, files, "app", "config", "lib")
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
var healthVersion = regexp.MustCompile(`^8\.(1\.[0-9]+(\.[0-9]+)?|2\.0\.alpha)$`)

// Inspect locked specs, not the Ruby dependency declarations or Bundler hooks.
func supportsHealth(lock []byte) bool {
	var section, remote string
	var specs bool
	versions := map[string]string{}
	for line := range strings.Lines(string(lock)) {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case !strings.HasPrefix(line, " "):
			section, remote, specs = line, "", false
		case strings.HasPrefix(line, "  remote: "):
			remote = strings.TrimPrefix(line, "  remote: ")
		case line == "  specs:":
			specs = true
		default:
			match := lockedHealthGem.FindStringSubmatch(line)
			if match == nil {
				continue
			}
			if !specs || !(section == "GEM" && remote == "https://rubygems.org/" ||
				section == "GIT" && remote == "https://github.com/rails/rails.git") ||
				versions[match[1]] != "" || !healthVersion.MatchString(match[2]) {
				return false
			}
			versions[match[1]] = match[2]
		}
	}
	return len(versions) == 2 && versions["railties"] == versions["actionpack"]
}
