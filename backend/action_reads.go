package main

import (
	"slices"
	"strings"

	"github.com/dop251/goja/ast"
)

// A plan is immutable after compilation. It is the union of all arguments of
// one step (or all tests sharing one observation, e.g. choose).
type actionReads struct {
	ids                     []string
	js, usesCSS, alias, all bool
}

func (r *actionReads) include(id string) {
	if id != "" && !slices.Contains(r.ids, id) {
		r.ids = append(r.ids, id)
	}
}
func (r *actionReads) merge(other actionReads) {
	r.js = r.js || other.js
	r.usesCSS = r.usesCSS || other.usesCSS
	r.alias = r.alias || other.alias
	r.all = r.all || other.all
	for _, id := range other.ids {
		r.include(id)
	}
}

func (r *actionReads) add(tree *ast.Program) {
	r.js = true
	if len(tree.Body) == 1 {
		if stmt, ok := tree.Body[0].(*ast.ExpressionStatement); ok {
			if f, ok := stmt.Expression.(*ast.FunctionLiteral); ok {
				r.walk(f.Body)
				return
			}
		}
	}
	r.all = true
}

func ident(e ast.Expression) string {
	if id, ok := e.(*ast.Identifier); ok {
		return id.Name.String()
	}
	return ""
}
func actionLiteral(e ast.Expression) (string, bool) {
	switch v := e.(type) {
	case *ast.StringLiteral:
		return v.Value.String(), true
	case *ast.TemplateLiteral:
		if v.Tag == nil && len(v.Expressions) == 0 && len(v.Elements) == 1 {
			return v.Elements[0].Parsed.String(), true
		}
	}
	return "", false
}

// Recognise direct, non-escaping reads. Unknown syntax, computed keys, aliases,
// indirect calls and access to the global object get the full immutable view.
// Never evaluate a template twice to discover dependencies.
func (r *actionReads) walk(node ast.Node) {
	if node == nil || r.all {
		return
	}
	switch n := node.(type) {
	case *ast.BlockStatement:
		for _, s := range n.List {
			r.walk(s)
		}
	case *ast.IfStatement:
		r.walk(n.Test)
		r.walk(n.Consequent)
		r.walk(n.Alternate)
	case *ast.ReturnStatement:
		r.walk(n.Argument)
	case *ast.ExpressionStatement:
		r.walk(n.Expression)
	case *ast.EmptyStatement, *ast.StringLiteral, *ast.NumberLiteral, *ast.BooleanLiteral, *ast.NullLiteral:
	case *ast.VariableStatement:
		for _, b := range n.List {
			r.walk(b)
		}
	case *ast.LexicalDeclaration:
		for _, b := range n.List {
			r.walk(b)
		}
	case *ast.Binding:
		if _, ok := n.Target.(*ast.Identifier); !ok {
			r.all = true
		}
		r.walk(n.Initializer)
	case *ast.BinaryExpression:
		r.walk(n.Left)
		r.walk(n.Right)
	case *ast.UnaryExpression:
		r.walk(n.Operand)
	case *ast.ConditionalExpression:
		r.walk(n.Test)
		r.walk(n.Consequent)
		r.walk(n.Alternate)
	case *ast.OptionalChain:
		r.walk(n.Expression)
	case *ast.Optional:
		r.walk(n.Expression)
	case *ast.TemplateLiteral:
		if n.Tag != nil {
			r.all = true
		}
		for _, e := range n.Expressions {
			r.walk(e)
		}
	case *ast.ArrayLiteral:
		for _, e := range n.Value {
			r.walk(e)
		}
	case *ast.ObjectLiteral:
		for _, e := range n.Value {
			r.walk(e)
		}
	case *ast.PropertyKeyed:
		if n.Computed {
			r.walk(n.Key)
		}
		r.walk(n.Value)
	case *ast.PropertyShort:
		r.walk(&n.Name)
		r.walk(n.Initializer)
	case *ast.Identifier:
		switch n.Name.String() {
		case "entity":
			r.alias = true
		case "states", "globalThis", "eval", "Function", "helpers":
			r.all = true
		case "cssVar", "setCssVar", "setCssGroup":
			r.usesCSS = true
		}
	case *ast.DotExpression:
		if ident(n.Left) == "states" {
			r.include(n.Identifier.Name.String())
			return
		}
		r.walk(n.Left)
	case *ast.BracketExpression:
		left := n.Left
		if opt, ok := left.(*ast.Optional); ok {
			left = opt.Expression
		}
		if ident(left) == "states" {
			if id, ok := actionLiteral(n.Member); ok {
				r.include(id)
			} else {
				r.all = true
			}
			return
		}
		r.walk(n.Left)
		r.walk(n.Member)
	case *ast.CallExpression:
		callee := ident(n.Callee)
		if dot, ok := n.Callee.(*ast.DotExpression); ok && ident(dot.Left) == "helpers" {
			callee = "helpers." + dot.Identifier.Name.String()
		}
		switch callee {
		case "cssVar", "setCssVar", "setCssGroup", "helpers.cssVar", "helpers.setCssVar", "helpers.setCssGroup":
			r.usesCSS = true
		case "helpers.timerRemaining":
			if len(n.ArgumentList) > 0 {
				arg := n.ArgumentList[0]
				if id, ok := actionLiteral(arg); ok {
					r.include(id)
				} else if ident(arg) != "entity" {
					// The ordinary walk below resolves states["timer.id"].
					// Other expressions can produce an arbitrary string ID.
					ref, indexed := arg.(*ast.BracketExpression)
					if !indexed || ident(ref.Left) != "states" {
						r.all = true
					}
				}
			}
		case "helpers.state", "helpers.isLegal":
			if len(n.ArgumentList) > 0 {
				if path, ok := actionLiteral(n.ArgumentList[0]); ok {
					bits := strings.SplitN(path, ".", 3)
					if len(bits) > 2 {
						path = bits[0] + "." + bits[1]
					}
					r.include(path)
				} else {
					r.all = true
				}
			}
		case "String", "Number", "Boolean", "parseInt", "parseFloat", "isFinite", "isNaN", "runAction", "helpers.runAction", "helpers.timeAgo":
		default:
			r.all = true
		}
		for _, arg := range n.ArgumentList {
			r.walk(arg)
		}
	default:
		r.all = true
	}
}
