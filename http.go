package shifter

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed rails.rb
var railsParser string

const environment = `require "rails"
require "action_controller/railtie"

class NumbersApp < Rails::Application
  config.load_defaults 8.0
  config.root = File.expand_path("..", __dir__)
  config.api_only = true
  config.eager_load = false
  config.logger = Logger.new(nil)
  config.secret_key_base = SecureRandom.hex(64)
end

Rails.application.initialize!
`

const controllerHeader = `class NumbersController < ActionController::API
  before_action do
    raw = params[:n]
    unless request.path_parameters[:format].nil? && /\A[+-]?[0-9]+\z/.match?(raw) && raw.to_i.between?(-2147483648, 2147483647)
      render plain: "invalid number\n", status: 400
    end
  end

`

type endpoint struct {
	Name, Key, Value, Type string
}

// ToRails translates the GET API in main.go into files for a Rails API application.
func ToRails(mainGo []byte) (map[string][]byte, error) {
	endpoints, err := readHTTP(mainGo)
	if err != nil {
		return nil, err
	}
	var routes, controller strings.Builder
	routes.WriteString("Rails.application.routes.draw do\n")
	controller.WriteString(controllerHeader)
	for i, ep := range endpoints {
		fmt.Fprintf(&routes, "  get \"/%s/:n\", to: \"numbers#calc_%s\"\n", ep.Name, ep.Name)
		if i != 0 {
			controller.WriteByte('\n')
		}
		fmt.Fprintf(&controller, "  def calc_%s\n    n = params[:n].to_i\n    render json: { %s: %s }\n  end\n", ep.Name, ep.Key, ep.Value)
	}
	routes.WriteString("end\n")
	controller.WriteString("end\n")
	return map[string][]byte{
		"config/environment.rb":                 []byte(environment),
		"config/routes.rb":                      []byte(routes.String()),
		"app/controllers/numbers_controller.rb": []byte(controller.String()),
	}, nil
}

// FromRails translates the routes and NumbersController into a Go net/http API.
func FromRails(routes, controller []byte) ([]byte, error) {
	data, err := json.Marshal([]string{string(routes), string(controller), controllerHeader})
	if err != nil {
		return nil, err
	}
	var endpoints []endpoint
	if err := readRuby(data, &endpoints, railsParser); err != nil {
		return nil, err
	}
	if err := checkEndpoints(endpoints); err != nil {
		return nil, err
	}
	return format.Source(goAPI(endpoints))
}

var inputVariable = regexp.MustCompile(`\bn\b`)
var routeName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Type-check each response expression as a pure function of n.
func checkEndpoints(endpoints []endpoint) error {
	var checks strings.Builder
	checks.WriteString("package main\n")
	for _, ep := range endpoints {
		if !inputVariable.MatchString(ep.Value) {
			return fmt.Errorf("%s の応答には n を使ってください", ep.Name)
		}
		if !validName(ep.Name) || !routeName.MatchString(ep.Name) ||
			slices.Contains([]string{"http", "json", "strconv", "string", "int64"}, ep.Name) ||
			!identifier.MatchString(ep.Key) || (ep.Type != "int" && ep.Type != "bool") {
			return fmt.Errorf("未対応のエンドポイントです (%s, %s)", ep.Name, ep.Key)
		}
		fmt.Fprintf(&checks, "func %s(n int) %s { return %s }\n", ep.Name, ep.Type, ep.Value)
	}
	_, err := readGo([]byte(checks.String()))
	return err
}

func goAPI(endpoints []endpoint) []byte {
	var out strings.Builder
	out.WriteString(`package main

import (
	"encoding/json"
	"net/http"
	"strconv"
)

func main() {
`)
	for _, ep := range endpoints {
		fmt.Fprintf(&out, "http.HandleFunc(\"GET /%s/{n}\", %s)\n", ep.Name, ep.Name)
	}
	out.WriteString("}\n")
	for _, ep := range endpoints {
		typ := ep.Type
		if typ == "int" {
			typ = "int64"
		}
		fmt.Fprintf(&out, `
func %s(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.ParseInt(r.PathValue("n"), 10, 32)
	if err != nil {
		http.Error(w, "invalid number", 400)
		return
	}
	json.NewEncoder(w).Encode(map[string]%s{%q: %s})
}
`, ep.Name, typ, ep.Key, ep.Value)
	}
	return []byte(out.String())
}

func readHTTP(source []byte) ([]endpoint, error) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", source, 0)
	if err != nil {
		return nil, err
	}
	var endpoints []endpoint
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name == "main" {
			continue
		}
		ep, err := response(fn)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", fn.Name, err)
		}
		endpoints = append(endpoints, ep)
	}
	if err := checkEndpoints(endpoints); err != nil {
		return nil, err
	}
	// Reject unmatched routes, extra statements and changes to the input guard.
	// Both syntax trees have their response values replaced by the same placeholder.
	skeleton := slices.Clone(endpoints)
	for i := range skeleton {
		skeleton[i].Value = "placeholder"
	}
	expected, err := parser.ParseFile(token.NewFileSet(), "expected.go", goAPI(skeleton), 0)
	if err != nil {
		return nil, err
	}
	var actual, want bytes.Buffer
	if err := format.Node(&actual, token.NewFileSet(), file); err != nil {
		return nil, err
	}
	if err := format.Node(&want, token.NewFileSet(), expected); err != nil {
		return nil, err
	}
	if !bytes.Equal(actual.Bytes(), want.Bytes()) {
		return nil, fmt.Errorf("ルート、ハンドラーの順序、または入力チェックが対象外です")
	}
	return endpoints, nil
}

func response(fn *ast.FuncDecl) (endpoint, error) {
	var ep endpoint
	if fn.Body == nil || len(fn.Body.List) != 3 {
		return ep, fmt.Errorf("入力、エラー処理、JSON 応答が必要です")
	}
	var obj *ast.CompositeLit
	ast.Inspect(fn.Body.List[2], func(node ast.Node) bool {
		if lit, ok := node.(*ast.CompositeLit); ok {
			obj = lit
			return false
		}
		return true
	})
	if obj == nil || len(obj.Elts) != 1 {
		return ep, fmt.Errorf("JSON のキーと式を1つ指定してください")
	}
	m, ok := obj.Type.(*ast.MapType)
	pair, keyed := obj.Elts[0].(*ast.KeyValueExpr)
	if !ok || !keyed || !isType(m.Key, "string") || !(isType(m.Value, "int64") || isType(m.Value, "bool")) {
		return ep, fmt.Errorf("map[string]int64 または map[string]bool が必要です")
	}
	key, ok := pair.Key.(*ast.BasicLit)
	if !ok || key.Kind != token.STRING {
		return ep, fmt.Errorf("キーに文字列を指定してください")
	}
	ep.Name = fn.Name.Name
	ep.Type = "int"
	if isType(m.Value, "bool") {
		ep.Type = "bool"
	}
	var err error
	ep.Key, err = strconv.Unquote(key.Value)
	if err != nil {
		return ep, err
	}
	ep.Value, err = expression(pair.Value, "n")
	pair.Value = ast.NewIdent("placeholder")
	return ep, err
}
