//go:build unit

package client_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly/client"
)

// OperationsSuite checks operations.gen.go, whose template is ours: it may hold data and calls, but no logic, because
// generated code counts toward no coverage.
type OperationsSuite struct {
	suite.Suite
}

// logic returns the statements and operators of a Go file that are more than declarations, returns and calls.
func logic(source []byte) ([]string, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, "operations.gen.go", source, 0)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	var found []string
	ast.Inspect(file, func(node ast.Node) bool {
		switch n := node.(type) {
		case *ast.BlockStmt, *ast.ReturnStmt, *ast.DeclStmt: // allowed
		case ast.Stmt, *ast.BinaryExpr, *ast.IndexExpr, *ast.TypeAssertExpr:
			found = append(found, fmt.Sprintf("%s: %T", files.Position(n.Pos()), n))
		default: // no statement
		}

		return true
	})

	return found, nil
}

func (s *OperationsSuite) TestNoLogic() {
	s.Run("the generated table has no logic", func() {
		source, err := os.ReadFile("operations.gen.go")
		s.Require().NoError(err)

		found, err := logic(source)

		s.Require().NoError(err)
		s.Empty(found)
	})

	s.Run("the check finds logic", func() {
		for _, statement := range []string{
			"if a {}", "for {}", "for range 3 {}", "switch {}", "a = b", "b := 1", "a++", "go f()", "defer f()", "f()",
			"return a && b", "return a[0]", "return a.(int)",
		} {
			found, err := logic([]byte("package p\nfunc g() {\n" + statement + "\n}\n"))

			s.Require().NoError(err, statement)
			s.NotEmpty(found, statement)
		}
	})

	s.Run("the check accepts an entry", func() {
		found, err := logic([]byte("package p\nfunc g() T {\nvar id string\nreturn T{Path: []any{&id}, " +
			"Call: func() error { return f(id) }}\n}\n"))

		s.Require().NoError(err)
		s.Empty(found)
	})
}

func (s *OperationsSuite) TestTable() {
	s.Run("an entry is filed under its ID and has as many arguments as variables", func() {
		for id, create := range client.Bindings() {
			binding := create()

			s.Equal(id, binding.Meta.ID)
			s.Len(binding.Path, len(binding.Meta.Args), id)
			s.NotNil(binding.Call, id)
		}
	})

	// The list is exact, because `make generate` does not report it when the check disappears: if the spec moves the
	// request body behind a $ref, the target of the overlay still exists, but the template no longer finds the extension.
	s.Run("exactly these operations require body fields, as the overlay says", func() {
		required := map[string][]string{}
		for id, create := range client.Bindings() {
			if fields := create().Meta.BodyRequired; len(fields) > 0 {
				required[id] = fields
			}
		}

		s.Equal(map[string][]string{"storePreference": {"data"}, "updateUser": {"role", "blocked"}}, required)
	})

	s.Run("deleting a user says that the data goes too, as the overlay says", func() {
		create, ok := client.Bindings()["deleteUser"]
		s.Require().True(ok)

		s.Contains(create().Meta.Summary, "all data of the user")
	})

	s.Run("setting the primary currency answers with JSON, as the overlay says", func() {
		create, ok := client.Bindings()["primaryCurrency"]
		s.Require().True(ok)

		s.Equal([]string{"application/vnd.api+json"}, create().Meta.Responses)
	})

	s.Run("the answer is a list if data is an array", func() {
		for id, want := range map[string]bool{
			"listAccount": true, "triggerRecurrenceRecurrence": true,
			"getAccount": false, "getTag": false, "getAccountsAC": false, "deleteAccount": false, "downloadAttachment": false,
		} {
			create, ok := client.Bindings()[id]
			s.Require().True(ok, id)
			s.Equal(want, create().Meta.List, id)
		}
	})
}

func TestOperations(t *testing.T) {
	suite.Run(t, new(OperationsSuite))
}
