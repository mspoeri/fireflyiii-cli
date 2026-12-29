//go:build unit

package port_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

const portRule = "internal/port holds definitions only (\"Layer rules\" in docs/architecture.md): interfaces, types, " +
	"constants, sentinel errors (errors.New) and the methods Error and Unwrap of types named ...Error. Such a method " +
	"returns facts put together with +, texts of Error() and literals, and decides nothing: a text that depends on a " +
	"condition belongs in internal/handler. Checks " +
	"of the input as such belong in internal/handler; what needs the generated types or knowledge of the API belongs in " +
	"internal/adapter/firefly, behind the interface."

// errorMethod matches the receiver type and the name of a method that the port may have.
var errorMethod = regexp.MustCompile(`^\*?\w+Error\.(Error|Unwrap)$`)

// DefinitionsSuite checks the rule that the linter cannot: depguard sees imports, not logic.
type DefinitionsSuite struct {
	suite.Suite
}

// logic returns the functions and variables of a Go file that the port must not have. The source is read from the file
// if it is nil.
func logic(name string, source any) ([]string, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, name, source, 0)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	var found []string
	report := func(id *ast.Ident) { found = append(found, fmt.Sprintf("%s: %s", files.Position(id.Pos()), id.Name)) }
	for _, declaration := range file.Decls {
		switch d := declaration.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil || !errorMethod.MatchString(types.ExprString(d.Recv.List[0].Type)+"."+d.Name.Name) ||
				!returnsFacts(d.Body) {
				report(d.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				if v, ok := spec.(*ast.ValueSpec); ok && d.Tok == token.VAR && !isSentinel(v) {
					report(v.Names[0])
				}
			}
		default: // there is no other kind in a file that can be parsed
		}
	}

	return found, nil
}

func isSentinel(v *ast.ValueSpec) bool {
	if len(v.Values) != 1 {
		return false
	}
	call, ok := v.Values[0].(*ast.CallExpr)

	return ok && types.ExprString(call.Fun) == "errors.New" && len(call.Args) == 1 && isFact(call.Args[0])
}

// returnsFacts tells whether a method has nothing but one return statement with facts. This leaves no place for a
// branch or a loop.
func returnsFacts(body *ast.BlockStmt) bool {
	if body == nil || len(body.List) != 1 {
		return false
	}
	result, ok := body.List[0].(*ast.ReturnStmt)

	return ok && !slices.ContainsFunc(result.Results, func(e ast.Expr) bool { return !isFact(e) })
}

// isFact tells whether an expression only puts facts together. It lists what is allowed, because a choice has many
// forms: a function literal, a comparison, an index into a map, or a function such as cmp.Or.
func isFact(expression ast.Expr) bool {
	switch e := expression.(type) {
	case *ast.BasicLit, *ast.Ident:
		return true
	case *ast.SelectorExpr:
		return isFact(e.X)
	case *ast.BinaryExpr:
		return e.Op == token.ADD && isFact(e.X) && isFact(e.Y)
	case *ast.CallExpr:
		method, ok := e.Fun.(*ast.SelectorExpr)

		return ok && method.Sel.Name == "Error" && len(e.Args) == 0 && isFact(method.X)
	case *ast.CompositeLit:
		return !slices.ContainsFunc(e.Elts, func(element ast.Expr) bool { return !isFact(element) })
	default:
		return false
	}
}

func (s *DefinitionsSuite) TestNoLogic() {
	s.Run("the port holds definitions only", func() {
		names, err := filepath.Glob("*.go")
		s.Require().NoError(err)
		s.Require().Contains(names, "firefly.go")

		for _, name := range names {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			found, err := logic(name, nil)

			s.Require().NoError(err)
			s.Empty(found, portRule)
		}
	})

	s.Run("the check finds logic", func() {
		for _, declaration := range []string{
			"func Check(data []byte) error { return nil }", "func init() {}", "func (k Kind) String() string { return \"\" }",
			"func (e *XError) Check() error { return nil }", "func (k Kind) Error() string { return \"\" }",
			"func (e *XError) Detail() string { return \"\" }",
			"var check = func() {}", "var state int", "var pattern = regexp.MustCompile(`a`)",
			"var ErrX = errors.New(func() string { return \"\" }())",
		} {
			found, err := logic("p.go", "package p\n"+declaration)

			s.Require().NoError(err, declaration)
			s.Len(found, 1, declaration)
		}
	})

	s.Run("the check finds a choice in a method", func() {
		for _, body := range []string{
			`if e.A == "" { return "a" }; return e.A`,
			`switch e.A { case "": return "a" }; return e.A`,
			`switch any(e.A).(type) { default: return e.A }`,
			`select { default: return e.A }`,
			`for e.A == "" { return "a" }; return e.A`,
			`for range e.A { return e.A }; return "a"`,
			`return func() string { if e.A == "" { return "a" }; return e.A }()`,
			`return "a" + func() string { return e.A }()`,
			`text := e.A; return text`,
			`return map[bool]string{true: "a"}[e.A == ""]`,
			`return e.A == "" && e.B == ""`,
			`return cmp.Or(e.A, "a")`,
			`return e.detail()`,
			``,
		} {
			found, err := logic("p.go", "package p\nfunc (e *XError) Error() string { "+body+" }")

			s.Require().NoError(err, body)
			s.Len(found, 1, body)
		}
	})

	s.Run("the check allows a method that puts facts together", func() {
		for _, method := range []string{
			`Error() string { return "a" }`, `Error() string { return ErrX.Error() + ": " + e.Cause.Error() }`,
			`Unwrap() error { return e.Cause }`, `Unwrap() []error { return []error{ErrX, e.Cause} }`,
		} {
			found, err := logic("p.go", "package p\nfunc (e *XError) "+method)

			s.Require().NoError(err, method)
			s.Empty(found, method)
		}
	})
}

func TestDefinitions(t *testing.T) {
	suite.Run(t, new(DefinitionsSuite))
}
