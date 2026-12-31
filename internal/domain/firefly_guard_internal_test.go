//go:build unit

package domain

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	guardFile = "firefly_guard.go"
	guardRule = "the service reaches the port only through guardedAPI, which refuses changes in read-only mode; so no " +
		"other file names FireflyAPI or an interface that is a part of it"

	methodRule = "a method of the port that can change something needs a method of guardedAPI that asks allow, and an " +
		"entry in changing; any other method belongs into reading"
)

// reading returns the methods of the port that change nothing, whatever they are called with.
func reading() []string {
	return []string{
		"Check", "CheckQuery", "ExtentOf", "LinkTypes", "Links", "Loss", "MaxLength", "Names", "Operations",
		"SearchTransactions", "Splits", "StoredText", "Transaction", "Validate",
	}
}

// changingMethod is a call of a method of the port that can change something.
type changingMethod struct {
	// operation is the one that the guard has to ask for.
	operation string
	call      func(ctx context.Context, api port.FireflyAPI) error
}

func changing() map[string]changingMethod {
	const operation = "any"

	return map[string]changingMethod{
		"Call": {operation, func(ctx context.Context, api port.FireflyAPI) error {
			_, err := api.Call(ctx, port.FireflyRequest{OperationID: operation})

			return err
		}},
		"CallAll": {operation, func(ctx context.Context, api port.FireflyAPI) error {
			_, err := api.CallAll(ctx, port.FireflyRequest{OperationID: operation})

			return err
		}},
		"StoreLink": {"storeTransactionLink", func(ctx context.Context, api port.FireflyAPI) error {
			_, err := api.StoreLink(ctx, port.Link{})

			return err
		}},
		"UpdateTransaction": {"updateTransaction", func(ctx context.Context, api port.FireflyAPI) error {
			_, err := api.UpdateTransaction(ctx, &port.Transaction{}, nil)

			return err
		}},
	}
}

// guardedFake records the names of the changing methods that reach it. Any other method panics.
type guardedFake struct {
	port.FireflyAPI

	operations []port.FireflyOperation
	got        []string
}

func (f *guardedFake) Operations() []port.FireflyOperation { return f.operations }

func (f *guardedFake) Call(context.Context, port.FireflyRequest) (port.FireflyResult, error) {
	f.got = append(f.got, "Call")

	return port.FireflyResult{}, nil
}

func (f *guardedFake) CallAll(context.Context, port.FireflyRequest) (port.FireflyResult, error) {
	f.got = append(f.got, "CallAll")

	return port.FireflyResult{}, nil
}

func (f *guardedFake) StoreLink(context.Context, port.Link) (string, error) {
	f.got = append(f.got, "StoreLink")

	return "", nil
}

func (f *guardedFake) UpdateTransaction(
	context.Context, *port.Transaction, []port.SplitChange,
) (port.Transaction, error) {
	f.got = append(f.got, "UpdateTransaction")

	return port.Transaction{}, nil
}

type GuardSuite struct {
	suite.Suite
}

func (s *GuardSuite) TestEveryMethod() {
	for portMethod := range reflect.TypeFor[port.FireflyAPI]().Methods() {
		name := portMethod.Name
		method, changes := changing()[name]
		s.NotEqual(changes, slices.Contains(reading(), name), "%s: %s", name, methodRule)
		if !changes {
			continue
		}
		s.Run(name, func() {
			for _, tc := range []struct {
				name            string
				readOnly        bool
				changes, others bool // what the operation of the method and another one do
				refused         bool
			}{
				{name: "refused in read-only mode", readOnly: true, changes: true, refused: true},
				{name: "passes if its own operation changes nothing", readOnly: true, others: true},
				{name: "passes without read-only mode", changes: true, others: true},
			} {
				fake := &guardedFake{operations: []port.FireflyOperation{
					{ID: method.operation, Changes: tc.changes}, {ID: "another", Changes: tc.others},
				}}

				err := method.call(s.T().Context(), newGuardedAPI(fake, tc.readOnly))

				if tc.refused {
					s.Require().ErrorIs(err, ErrReadOnly, tc.name)
					s.Empty(fake.got, tc.name)
				} else {
					s.Require().NoError(err, tc.name)
					s.Equal([]string{name}, fake.got, tc.name)
				}
			}
		})
	}
}

// portNames returns FireflyAPI and the names of the interfaces that it is made of and that send requests, as the
// package port declares them.
func (s *GuardSuite) portNames() []string {
	s.T().Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../port/firefly.go", nil, 0)
	s.Require().NoError(err)
	names := []string{"FireflyAPI"}
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.TypeSpec)
		if !ok || spec.Name.Name != "FireflyAPI" {
			return true
		}
		declared, ok := spec.Type.(*ast.InterfaceType)
		s.Require().True(ok)
		for _, member := range declared.Methods.List {
			// The methods of TextRules send nothing, whatever holds them.
			if part, ok := member.Type.(*ast.Ident); ok && part.Name != "TextRules" {
				names = append(names, part.Name)
			}
		}

		return false
	})

	return names
}

// bypasses returns the places in a Go file that select one of the names, be it the type in the package port or the
// field of [guardedAPI]. A second field with the port would go around the guard as well. The source is read from the
// file if it is nil.
func bypasses(name string, source any, names []string) ([]string, error) {
	files := token.NewFileSet()
	file, err := parser.ParseFile(files, name, source, 0)
	if err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}
	var found []string
	ast.Inspect(file, func(n ast.Node) bool {
		if selector, ok := n.(*ast.SelectorExpr); ok && slices.Contains(names, selector.Sel.Name) {
			found = append(found, files.Position(selector.Pos()).String())
		}

		return true
	})

	return found, nil
}

func (s *GuardSuite) TestNoBypass() {
	parts := s.portNames()
	s.Require().Subset(parts, []string{"FireflyAPI", "OperationAPI", "ListAPI", "LinkAPI", "EditAPI"})

	s.Run("no other file uses the port behind the guard", func() {
		names, err := filepath.Glob("*.go")
		s.Require().NoError(err)
		s.Require().Contains(names, guardFile)

		for _, name := range names {
			if name == guardFile || strings.HasSuffix(name, "_test.go") {
				continue
			}
			found, err := bypasses(name, nil, parts)

			s.Require().NoError(err)
			s.Empty(found, guardRule)
		}
	})

	s.Run("the check finds a bypass", func() {
		for source, want := range map[string]int{
			"func (f *F) A(x port.FireflyAPI) { f.api.FireflyAPI.Call(); g := f.api.FireflyAPI }": 3,
			"type F struct { raw port.OperationAPI }":                                             1,
			"type F struct { port.ListAPI }":                                                      1,
			"func (f *F) A() { f.api.Call() }":                                                    0,
		} {
			found, err := bypasses("f.go", "package p\n"+source, parts)

			s.Require().NoError(err)
			s.Len(found, want, source)
		}
	})
}

func TestGuard(t *testing.T) {
	suite.Run(t, new(GuardSuite))
}
