package csslv

import (
	"strings"

	"github.com/dop251/goja/ast"
	"github.com/dop251/goja/parser"
)

// Only elide gradient routes when every completing path returns a literal
// solid. Never infer a type from the current palette, entity state or theme.
// Parse the same function body as the binding engine, without executing it.
func (b *builder) solidBackground(src string) bool {
	if solid, ok := b.solidTemplates[src]; ok {
		return solid
	}
	solid := returnsSolid(strings.TrimSpace(src))
	if b.solidTemplates != nil {
		b.solidTemplates[src] = solid
	}
	return solid
}

func returnsSolid(src string) bool {
	if len(src) < 6 || len(src) > 16<<10 || !IsTemplate(src) || !strings.HasSuffix(src, "]]]") {
		return false
	}
	tree, err := parser.ParseFile(nil, "binding.js", "(function(){\n"+src[3:len(src)-3]+"\n})", 0, parser.WithDisableSourceMaps)
	if err != nil || len(tree.Body) != 1 {
		return false
	}
	s, ok := tree.Body[0].(*ast.ExpressionStatement)
	if !ok {
		return false
	}
	fn, ok := s.Expression.(*ast.FunctionLiteral)
	if !ok {
		return false
	}
	valid, complete := solidPaths(fn.Body)
	return valid && complete
}

// valid rejects any unproven return or control flow. complete distinguishes
// an if with a following fallback from an implicit undefined result.
func solidPaths(stmt ast.Statement) (valid, complete bool) {
	switch s := stmt.(type) {
	case *ast.BlockStatement:
		for _, child := range s.List {
			ok, done := solidPaths(child)
			if !ok {
				return false, false
			}
			complete = complete || done
		}
		return true, complete
	case *ast.IfStatement:
		ok1, done1 := solidPaths(s.Consequent)
		ok2, done2 := solidPaths(s.Alternate)
		return ok1 && ok2, done1 && done2
	case *ast.ReturnStatement:
		return solidLiteral(s.Argument), true
	case nil, *ast.EmptyStatement, *ast.VariableStatement, *ast.LexicalDeclaration, *ast.ExpressionStatement:
		return true, false
	}
	return false, false
}

func solidLiteral(expr ast.Expression) bool {
	var value string
	switch e := expr.(type) {
	case *ast.ConditionalExpression:
		return solidLiteral(e.Consequent) && solidLiteral(e.Alternate)
	case *ast.StringLiteral:
		value = e.Value.String()
	case *ast.TemplateLiteral:
		if e.Tag != nil || len(e.Expressions) != 0 || len(e.Elements) != 1 || !e.Elements[0].Valid {
			return false
		}
		value = e.Elements[0].Parsed.String()
	default:
		return false
	}
	value = strings.TrimSpace(value)
	if value == "none" {
		return true
	}
	if isGradient(value) || varStart.MatchString(value) {
		return false
	}
	_, err := Convert("rgb", value)
	return err == nil
}
