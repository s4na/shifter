package module

import (
	"go/version"
	"regexp"
	"strings"
)

var (
	host          = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(\.[a-z0-9][a-z0-9-]*)+$`)
	moduleVersion = regexp.MustCompile(`^v[0-9]+(\.[0-9]+){0,2}([-+][a-zA-Z0-9.+-]+)?$`)
	goVersion     = regexp.MustCompile(`^1\.[0-9]+(\.[0-9]+|(?:rc|beta)[0-9]+)?$`)
)

// Read only unquoted directives. A require or replace under the selected
// namespace can change which module provides an import, even if a directory
// with that name is present on disk. Never interpret replacement targets.
func declaration(data string) (string, error) {
	var name, block string
	modern := false
	var dependencies []string
	for line := range strings.SplitSeq(data, "\n") {
		if p, _, found := strings.Cut(line, "//"); found {
			if p != "" && !strings.HasSuffix(p, " ") && !strings.HasSuffix(p, "\t") {
				return "", errModule
			}
			line = p
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		if strings.ContainsAny(line, "\x00\"`") || strings.Contains(line, "/*") {
			return "", errModule
		}
		op, args := fields[0], fields[1:]
		if block != "" {
			if op == ")" && len(args) == 0 {
				block = ""
				continue
			}
			op, args = block, fields
		} else if len(args) == 1 && args[0] == "(" {
			switch op {
			case "require", "exclude", "replace", "retract", "tool", "ignore":
				block = op
				continue
			}
			return "", errModule
		}
		if len(args) == 0 || strings.ContainsAny(line, "()") {
			return "", errModule
		}
		switch op {
		case "module":
			first, _, _ := strings.Cut(args[0], "/")
			if name != "" || len(args) != 1 || !validPath(args[0]) || !host.MatchString(first) {
				return "", errModule
			}
			name = args[0]
		case "require", "replace":
			if !validPath(args[0]) || !dependency(op, args) {
				return "", errModule
			}
			dependencies = append(dependencies, args[0])
		case "go":
			if modern || len(args) != 1 || !goVersion.MatchString(args[0]) || version.Compare("go"+args[0], "go1.22") < 0 {
				return "", errModule
			}
			modern = true
		case "toolchain", "tool", "ignore", "exclude", "retract":
			// These directives cannot map an import to another directory.
		default:
			return "", errModule
		}
	}
	if name == "" || block != "" || !modern {
		return "", errModule
	}
	for _, dep := range dependencies {
		if dep == name || strings.HasPrefix(dep, name+"/") {
			return "", errModule
		}
	}
	return name, nil
}

func dependency(op string, args []string) bool {
	if op == "require" {
		return len(args) == 2 && moduleVersion.MatchString(args[1])
	}
	if len(args) > 1 && moduleVersion.MatchString(args[1]) {
		args = args[1:]
	}
	if len(args) < 3 || args[1] != "=>" {
		return false
	}
	if len(args) == 4 {
		return validPath(args[2]) && moduleVersion.MatchString(args[3])
	}
	target := args[2]
	return len(args) == 3 && (target == "." || target == ".." || strings.HasPrefix(target, "./") ||
		strings.HasPrefix(target, "../") || strings.HasPrefix(target, "/"))
}
