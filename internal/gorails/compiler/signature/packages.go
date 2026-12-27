package signature

// PackageResults supplies the arity for multi-value calls and the types
// needed by the emitter. An empty entry leaves a result type unspecified.
func PackageResults(pkg, name string) []string {
	switch pkg + "." + name {
	case "sha256.Sum256":
		return []string{"[32]byte"}
	case "template.ParseFS":
		return []string{"*template.Template", ""}
	case "strconv.ParseInt":
		return []string{"int64", "error"}
	case "url.QueryUnescape", "url.PathUnescape":
		return []string{"string", "error"}
	case "strings.Cut":
		return []string{"string", "string", "bool"}
	case "strings.EqualFold":
		return []string{"bool"}
	case "strconv.FormatInt", "url.QueryEscape", "url.PathEscape", "strings.ReplaceAll", "strings.TrimLeft":
		return []string{"string"}
	case "net.SplitHostPort":
		return []string{"", "", ""}
	case "reference.ParseNormalizedNamed", "context.WithTimeout",
		"fmt.Fprint", "fmt.Fprintln", "fmt.Fprintf", "http.NewRequest",
		"http.NewRequestWithContext", "io.ReadAll", "io.WriteString",
		"json.Marshal", "mime.ParseMediaType", "strconv.Atoi", "strings.CutPrefix":
		return []string{"", ""}
	}
	return nil
}
