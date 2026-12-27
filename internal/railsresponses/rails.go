// Package railsresponses translates individual Rails controller replies into Go.
package railsresponses

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/format"
	"io/fs"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/s4na/shifter/internal/railsparse"
	rubysource "github.com/s4na/shifter/internal/source/ruby"
)

// Reply identifies a call site. A method name alone cannot determine
// which response should be sent or whether the user is allowed to receive it.
type Reply struct {
	Key                string `json:"key"`
	File               string `json:"file"`
	Line               int    `json:"line"`
	Column             int    `json:"column"`
	Controller         string `json:"controller"`
	Action             string `json:"action"`
	Kind               string `json:"kind"`
	Helper             string `json:"helper,omitempty"`
	Status             int    `json:"status"`
	Value              string `json:"value,omitempty"`
	Flash              *Flash `json:"flash,omitempty"`
	ReviewDeclarations bool   `json:"review_declarations,omitempty"`
}

// Flash is a literal message for the next request. It requires a store.
type Flash struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

type Issue struct {
	File       string `json:"file"`
	Line       int    `json:"line"`
	Column     int    `json:"column"`
	Controller string `json:"controller"`
	Reason     string `json:"reason"`
}

type Report struct {
	Responses []Reply `json:"responses"`
	Issues    []Issue `json:"issues"`
}

//go:embed rails.rb
var replyReader string

//go:embed responses.go.txt
var goReplies string

// Inspect reads explicit controller replies independently of route discovery.
func Inspect(root string) (Report, error) {
	files, err := railsparse.Controllers(root)
	if err != nil {
		return Report{}, err
	}
	return InspectFiles(files, nil)
}

// InspectFiles locates replies in a controller snapshot. Only project
// translation supplies named paths from the corresponding route report.
func InspectFiles(files, namedPaths map[string]string) (Report, error) {
	program := railsparse.WithControllers(replyReader)
	r, err := rubysource.Parse[Report]("Rails response analysis", program, []any{files, namedPaths})
	if err != nil {
		return Report{}, err
	}
	kept := r.Responses[:0]
	for _, reply := range r.Responses {
		if !reply.valid() {
			r.Issues = append(r.Issues, Issue{reply.File, reply.Line, reply.Column, reply.Controller, "unsupported Rails response or redirect path"})
			continue
		}
		kept = append(kept, reply)
	}
	r.Responses = kept
	return r, nil
}

// Redirects carry a root-relative path only. The application supplying
// the destination must use its own configured origin.
var localPath = regexp.MustCompile(`^/([a-zA-Z0-9_-]+/)*[a-zA-Z0-9_-]*$`)
var localRoute = regexp.MustCompile(`^/([a-zA-Z0-9_-]+/)*:[a-zA-Z_][a-zA-Z0-9_]*(/[a-zA-Z0-9_-]+)*$`)
var routeHelper = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]*_(path|url)$`)

func (r Reply) valid() bool {
	if !fs.ValidPath(r.File) || strings.ContainsAny(r.File, "\\:") || !strings.HasSuffix(r.File, ".rb") ||
		strings.IndexFunc(r.File, unicode.IsControl) >= 0 || r.Line <= 0 || r.Column <= 0 ||
		r.Key != fmt.Sprintf("%s:%d:%d", r.File, r.Line, r.Column) || !utf8.ValidString(r.Value) ||
		r.Controller == "" || r.Action == "" || r.Status < 200 || r.Status > 599 {
		return false
	}
	if f := r.Flash; f != nil {
		if (r.Kind != "redirect" && r.Kind != "route_redirect") || r.Helper == "" ||
			(f.Kind != "notice" && f.Kind != "alert") || !utf8.ValidString(f.Message) {
			return false
		}
	}
	switch r.Kind {
	case "head":
		return r.Helper == "" && r.Value == ""
	case "plain", "json":
		return r.Helper == "" && r.Status != 204 && r.Status != 205 && r.Status != 304
	case "redirect", "route_redirect":
		switch r.Status {
		case 301, 302, 303, 307, 308:
			if r.Kind == "route_redirect" {
				return routeHelper.MatchString(r.Helper) && localRoute.MatchString(r.Value)
			}
			return (r.Helper == "" || routeHelper.MatchString(r.Helper)) && localPath.MatchString(r.Value)
		}
	}
	return false
}

// Generate emits a library without route dispatch or authorization decisions.
func Generate(r Report, partial bool) (map[string][]byte, error) {
	if len(r.Responses) == 0 {
		return nil, fmt.Errorf("変換できる応答がありません")
	}
	if len(r.Issues) != 0 && !partial {
		return nil, fmt.Errorf("未対応の箇所が %d 件あります。出力先を省略して内容を確認してください", len(r.Issues))
	}
	var code bytes.Buffer
	code.WriteString(goReplies)
	seen := map[string]bool{}
	for _, reply := range r.Responses {
		if reply.ReviewDeclarations && !partial {
			return nil, fmt.Errorf("応答を使う前にコントローラーの宣言を確認してください")
		}
		if !reply.valid() || seen[reply.Key] {
			return nil, fmt.Errorf("応答の内容または宣言位置が不正です")
		}
		seen[reply.Key] = true
		var flash Flash
		if reply.Flash != nil {
			flash = *reply.Flash
		}
		fmt.Fprintf(&code, "%q: {%q,%d,%q,Flash{%q,%q}},\n", reply.Key, reply.Kind, reply.Status, reply.Value, flash.Kind, flash.Message)
	}
	code.WriteString("}\n")
	out, err := format.Source(code.Bytes())
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"responses.go": out, "responses.json": append(data, '\n')}, nil
}
