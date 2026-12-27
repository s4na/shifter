package endpoint

import "encoding/json"

// RenderOptions describes the source serialization convention and whether
// the destination must expose explicit bindings for unresolved handlers.
type RenderOptions struct {
	GoOrigin     bool
	Manual       bool
	FlowBindings bool
}

func (e Spec) MediaType() string {
	if e.ContentType != "" {
		return e.ContentType
	}
	switch e.Kind {
	case RailsRedirect:
		return "text/html; charset=UTF-8"
	case "empty", RailsHealth:
		return ""
	case "text":
		return "text/plain; charset=utf-8"
	default:
		return "application/json"
	}
}

// Go's json.Encoder appends a newline, while Rails serializes JSON without it.
func BodyJSON(data any, goOrigin bool) string {
	// Generation serializes the entire plan before rendering a response.
	body, _ := json.Marshal(data)
	if goOrigin {
		body = append(body, '\n')
	}
	return string(body)
}

func ErrorJSON(status int, data any, goOrigin bool) string {
	if !goOrigin && data == nil && status != 200 {
		return ""
	}
	return BodyJSON(data, goOrigin)
}
