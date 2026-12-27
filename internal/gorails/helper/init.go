package helper

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// A path without a dot need not be a standard package. Keep the set
// explicit, excluding imports that register handlers or load drivers.
func standard(full string) bool {
	switch full {
	case "bytes", "crypto/sha256", "encoding/base64", "encoding/hex", "encoding/json",
		"errors", "fmt", "math", "mime", "net/url", "slices", "strconv", "strings",
		"time", "unicode", "unicode/utf8":
		return true
	}
	return false
}

// SafeInitialization checks all files, including files without a selected
// helper. Even a discarded variable can invoke code during package startup.
func SafeInitialization(files []*ast.File) bool {
	if len(files) == 0 {
		return false
	}
	for _, file := range files {
		if file == nil || file.Name.Name == "main" || file.Name.Name != files[0].Name.Name {
			return false
		}
		for _, spec := range file.Imports {
			full, err := strconv.Unquote(spec.Path.Value)
			if err != nil || !standard(full) ||
				spec.Name != nil && (spec.Name.Name == "_" || spec.Name.Name == ".") {
				return false
			}
		}
		if !InertDeclarations(file) {
			return false
		}
	}
	return true
}

// InertDeclarations checks startup effects even when the compiler never
// reads a global. Server packages have a different import policy.
func InertDeclarations(file *ast.File) bool {
	for _, group := range file.Comments {
		for _, line := range group.List {
			if strings.HasPrefix(line.Text, "//go:debug") || strings.HasPrefix(line.Text, "//go:embed") || strings.HasPrefix(line.Text, "//go:linkname") {
				return false
			}
		}
	}
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil && d.Name.Name == "init" {
				return false
			}
		case *ast.GenDecl:
			if d.Tok == token.VAR {
				for _, spec := range d.Specs {
					if len(spec.(*ast.ValueSpec).Values) != 0 {
						return false
					}
				}
			}
		}
	}
	return true
}

// A package can be safe to import while still offering operations that
// write to arguments or external streams. Leave all such calls unlinked.
func operation(full, name string) bool {
	if !standard(full) || !ast.IsExported(name) {
		return false
	}
	switch full {
	case "strings", "unicode", "math", "net/url":
		return true
	case "strconv":
		return !strings.HasPrefix(name, "Append")
	case "unicode/utf8":
		return name != "EncodeRune" && name != "AppendRune"
	}
	switch full + "." + name {
	case "bytes.NewReader", "crypto/sha256.Sum256", "encoding/hex.EncodeToString",
		"encoding/hex.DecodeString", "encoding/json.Marshal", "errors.New", "errors.Is",
		"fmt.Sprintf", "fmt.Sprint", "fmt.Sprintln", "fmt.Errorf", "mime.ParseMediaType",
		"slices.Contains", "slices.Index", "slices.Clone", "slices.Equal":
		return true
	}
	return false
}
