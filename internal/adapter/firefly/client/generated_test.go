//go:build unit

package client_test

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/suite"
)

// GeneratedSuite checks the structure of the generated files, which no linter reads.
type GeneratedSuite struct {
	suite.Suite
}

func (s *GeneratedSuite) TestImports() {
	allowed := []string{
		"bytes", "context", "encoding/json", "errors", "fmt", "io", "net/http", "net/url", "strings", "time",
		"github.com/oapi-codegen/runtime",
	}

	files, err := filepath.Glob("*.gen.go")
	s.Require().NoError(err)
	s.Require().Contains(files, "api.gen.go")

	for _, name := range files {
		s.Run(name, func() {
			file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
			s.Require().NoError(err)

			for _, spec := range file.Imports {
				path, err := strconv.Unquote(spec.Path.Value)
				s.Require().NoError(err)
				s.Contains(allowed, path)
			}
		})
	}
}

func TestGenerated(t *testing.T) {
	suite.Run(t, new(GeneratedSuite))
}
