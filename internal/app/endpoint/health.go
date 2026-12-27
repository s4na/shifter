package endpoint

import (
	"fmt"
	"strings"
)

// RailsHealth negotiates HTML or JSON at request time.
const RailsHealth = "rails_health"
const HealthTarget = "rails/health#show"

func validateHealth(e Spec) error {
	r := e.Route
	if r.Method != "GET" || r.Target != HealthTarget || r.Action != "" ||
		(r.PathStyle != "rails" && r.PathStyle != "rails-no-format") ||
		!strings.HasPrefix(r.Path, "/") || strings.ContainsAny(r.Path, ":*") {
		return fmt.Errorf("expected a fixed GET route to the Rails health action")
	}
	for key, d := range r.Defaults {
		if key != "format" || (d.Value != "html" && d.Value != "json") {
			return fmt.Errorf("unsupported Rails health route defaults")
		}
	}
	if e.Status != 200 || e.ContentType != "" || e.Body != nil || e.SQL != "" || len(e.Args)+len(e.Fields) != 0 ||
		e.Failure != nil || e.FailureStatus != 0 || e.Missing != nil || e.MissingStatus != 0 {
		return fmt.Errorf("unexpected Rails health response override")
	}
	return nil
}
