// Package shifter converts small integer functions between Go and Ruby.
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
	"go/types"
	"os/exec"
	"regexp"
	"strings"
)

//go:embed parse.rb
var rubyParser string

// ToGo uses Ruby's standard Ripper parser. The input is never evaluated.
func ToGo(source []byte) ([]byte, error) {
	var functions []function
	if err := readRuby(source, &functions, `puts JSON.generate(statements(parse(STDIN.read).last).map { |node| function(node) })`); err != nil {
		return nil, err
	}
	var out strings.Builder
	out.WriteString("package main\n")
	for _, f := range functions {
		fmt.Fprintf(&out, "\nfunc %s(%s int) %s {\n", f.Name, f.Param, f.Type)
		if f.Condition == "" {
			fmt.Fprintf(&out, "return %s\n", f.Value)
		} else {
			fmt.Fprintf(&out, "if %s { return %s } else { return %s }\n", f.Condition, f.Value, f.Other)
		}
		out.WriteString("}\n")
	}
	// Check the inferred types, both branches and the common syntax before emitting Go.
	code := []byte(out.String())
	if _, err := readGo(code); err != nil {
		return nil, err
	}
	return format.Source(code)
}

func readRuby(source []byte, target any, script string) error {
	cmd := exec.Command("ruby", "--disable-gems", "-e", rubyParser, "-e", script)
	cmd.Stdin = bytes.NewReader(source)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("Ruby の解析に失敗しました (%w) %s", err, strings.TrimSpace(stderr.String()))
	}
	return json.Unmarshal(data, target)
}

// ToRuby converts a Go source file with integer functions into Ruby methods.
func ToRuby(source []byte) ([]byte, error) {
	functions, err := readGo(source)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	for i, f := range functions {
		if i > 0 {
			out.WriteString("\n")
		}
		fmt.Fprintf(&out, "def %s(%s)\n", f.Name, f.Param)
		if f.Condition == "" {
			fmt.Fprintf(&out, "  %s\n", f.Value)
		} else {
			fmt.Fprintf(&out, "  if %s\n    %s\n  else\n    %s\n  end\n", f.Condition, f.Value, f.Other)
		}
		out.WriteString("end\n")
	}
	return []byte(out.String()), nil
}

// Expressions use the common, fully parenthesized subset of the two languages.
type function struct {
	Name, Param, Type       string
	Condition, Value, Other string
}

var identifier = regexp.MustCompile(`^[a-z][a-zA-Z0-9_]*$`)
var decimal = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

func validName(name string) bool {
	const reserved = " alias and begin break case class def defined do else elsif end ensure false for if in module next nil not or redo rescue retry return self super then true undef unless until when while yield main init int bool "
	return identifier.MatchString(name) && !token.IsKeyword(name) && !strings.Contains(reserved, " "+name+" ")
}

func readGo(source []byte) ([]function, error) {
	set := token.NewFileSet()
	file, err := parser.ParseFile(set, "input.go", source, 0)
	if err != nil {
		return nil, err
	}
	if file.Name.Name != "main" || len(file.Decls) == 0 || len(file.Imports) != 0 {
		return nil, fmt.Errorf("package main に関数だけを定義してください")
	}
	if _, err := new(types.Config).Check("main", set, []*ast.File{file}, nil); err != nil {
		return nil, err
	}
	var functions []function
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Type.TypeParams != nil || fn.Body == nil ||
			!validName(fn.Name.Name) || fn.Type.Params.NumFields() != 1 || fn.Type.Results.NumFields() != 1 {
			return nil, fmt.Errorf("%s は変換対象の関数ではありません", set.Position(decl.Pos()))
		}
		param, result := fn.Type.Params.List[0], fn.Type.Results.List[0]
		if len(param.Names) != 1 || !validName(param.Names[0].Name) || !isType(param.Type, "int") ||
			len(result.Names) != 0 || !(isType(result.Type, "int") || isType(result.Type, "bool")) {
			return nil, fmt.Errorf("%s は引数を int、戻り値を int または bool にしてください", fn.Name)
		}
		f := function{Name: fn.Name.Name, Param: param.Names[0].Name, Type: result.Type.(*ast.Ident).Name}
		if err := f.body(fn.Body); err != nil {
			return nil, fmt.Errorf("%s で変換できない処理があります: %w", f.Name, err)
		}
		functions = append(functions, f)
	}
	return functions, nil
}

func isType(expr ast.Expr, name string) bool {
	id, ok := expr.(*ast.Ident)
	return ok && id.Name == name
}

func (f *function) body(block *ast.BlockStmt) error {
	if len(block.List) != 1 {
		return fmt.Errorf("return または if と else を1つ指定してください")
	}
	var err error
	if branch, ok := block.List[0].(*ast.IfStmt); ok {
		other, ok := branch.Else.(*ast.BlockStmt)
		if !ok || branch.Init != nil {
			return fmt.Errorf("初期化を含まない if と else が必要です")
		}
		if f.Condition, err = expression(branch.Cond, f.Param); err != nil {
			return err
		}
		if f.Other, err = returned(other, f.Param); err != nil {
			return err
		}
		block = branch.Body
	}
	f.Value, err = returned(block, f.Param)
	return err
}

func returned(block *ast.BlockStmt, param string) (string, error) {
	if len(block.List) == 1 {
		if ret, ok := block.List[0].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
			return expression(ret.Results[0], param)
		}
	}
	return "", fmt.Errorf("1つの式を return してください")
}

func expression(node ast.Expr, param string) (string, error) {
	switch e := ast.Unparen(node).(type) {
	case *ast.Ident:
		if e.Name == param || e.Name == "true" || e.Name == "false" {
			return e.Name, nil
		}
	case *ast.BasicLit:
		if e.Kind == token.INT && decimal.MatchString(e.Value) {
			return e.Value, nil
		}
	case *ast.UnaryExpr:
		if e.Op == token.SUB || e.Op == token.NOT {
			x, err := expression(e.X, param)
			return "(" + e.Op.String() + x + ")", err
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.ADD, token.SUB, token.MUL, token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.LAND, token.LOR:
			x, err := expression(e.X, param)
			if err != nil {
				return "", err
			}
			y, err := expression(e.Y, param)
			return "(" + x + " " + e.Op.String() + " " + y + ")", err
		}
	}
	return "", fmt.Errorf("未対応の式 %s", types.ExprString(node))
}
