package endpoint

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/s4na/shifter/internal/routes"
)

const RailsRedirect = "rails_redirect"

// Only a configured origin may supply the scheme and authority. Both targets
// validate it independently of the request host and forwarding headers.
const OriginPattern = `https?://[A-Za-z0-9_-]+(?:\.[A-Za-z0-9_-]+)*(?::([1-9][0-9]{0,4}))?`
const SegmentPattern = `[A-Za-z0-9_~-]+`

var redirectTarget = regexp.MustCompile(`^redirect:(301|302|303|307|308):((?:/` + SegmentPattern + `)+)(?:/:([a-zA-Z_][a-zA-Z0-9_]*))?$`)

// Redirect returns the fixed path prefix and an optional final parameter.
// Keep the target self-contained even in a standalone router manifest.
func (e Spec) Redirect() (prefix, key string, err error) {
	r := e.Route
	m := redirectTarget.FindStringSubmatch(r.Target)
	if e.Kind != RailsRedirect || r.Method != "GET" || r.Action != "" ||
		(r.PathStyle != routes.RailsFormat && r.PathStyle != routes.RailsNoFormat) ||
		m == nil || strconv.Itoa(e.Status) != m[1] ||
		(m[3] != "" && !slices.Contains(strings.Split(r.Path, "/"), ":"+m[3])) {
		return "", "", errors.New("invalid routing redirect")
	}
	if e.ContentType != "" || e.Body != nil || e.SQL != "" || len(e.Args)+len(e.Fields) != 0 ||
		e.Failure != nil || e.FailureStatus != 0 || e.Missing != nil || e.MissingStatus != 0 {
		return "", "", errors.New("unexpected redirect override")
	}
	return m[2], m[3], nil
}
