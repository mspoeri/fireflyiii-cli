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
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

const portRule = "internal/port holds definitions only (\"Layer rules\" in docs/architecture.md): interfaces, types, " +
	"constants, sentinel errors (errors.New) and the methods Error, Unwrap and Detail of types named ...Error. Checks " +
	"of the input as such belong in internal/handler; what needs the generated types or knowledge of the API belongs in " +
	"internal/adapter/firefly, behind the interface."

// errorMethod matches the receiver type and the name of a method that the port may have.
var errorMethod = regexp.MustCompile(`^\*?\w+Error\.(Error|Unwrap|Detail)$`)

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
			if d.Recv == nil || !errorMethod.MatchString(types.ExprString(d.Recv.List[0].Type)+"."+d.Name.Name) {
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
	return len(v.Values) == 1 && strings.HasPrefix(types.ExprString(v.Values[0]), "errors.New(")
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
			"var check = func() {}", "var state int", "var pattern = regexp.MustCompile(`a`)",
		} {
			found, err := logic("p.go", "package p\n"+declaration)

			s.Require().NoError(err, declaration)
			s.Len(found, 1, declaration)
		}
	})
}

func TestDefinitions(t *testing.T) {
	suite.Run(t, new(DefinitionsSuite))
}
