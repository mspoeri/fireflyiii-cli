//go:build unit

package compose_test

import (
	"bytes"
	"errors"
	"flag"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
	"go.yaml.in/yaml/v3"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
)

const (
	goldenFile   = "testdata/commands.golden"
	goldenHeader = "# command\tflags\toperation id\tmethod and path\tnote"
	updateFlag   = "update"
	apiDir       = "../../../api/firefly-iii"
)

// TestMain adds the flag -update, which rewrites the golden file:
//
//	go test -tags unit -run TestFireflyCommandsSuite ./cmd/internal/compose/ -update
func TestMain(m *testing.M) {
	flag.Bool(updateFlag, false, "rewrite "+goldenFile)
	m.Run()
}

// pathMap is the paths object of an OpenAPI document: path, then method, then operation.
type pathMap map[string]map[string]yaml.Node

// specOperation is an operation of the vendored spec or of the overlay.
type specOperation struct {
	route   string // method and path
	overlay bool   // added by the overlay
}

// FireflyCommandsSuite checks the commands made from the operations of the adapter against the spec.
type FireflyCommandsSuite struct {
	suite.Suite

	specs      []cli.OperationSpec
	operations map[string]specOperation // by operation ID
	pending    []string
}

func (s *FireflyCommandsSuite) SetupSuite() {
	api := compose.FireflyAdapter(slog.New(slog.DiscardHandler), config.Firefly{})
	s.specs = handler.FireflySpecs(compose.FireflyDomain(api, config.Firefly{}).Operations())

	var spec struct {
		Paths pathMap `yaml:"paths"`
	}
	s.decode("v1.yaml", &spec)
	s.operations = map[string]specOperation{}
	s.add(spec.Paths, false)

	var overlay struct {
		Actions []struct {
			Target string    `yaml:"target"`
			Update yaml.Node `yaml:"update"`
		} `yaml:"actions"`
	}
	s.decode("overlay.yaml", &overlay)
	for i := range overlay.Actions {
		action := &overlay.Actions[i]
		if action.Target == "$.paths" {
			var paths pathMap
			s.Require().NoError(action.Update.Decode(&paths))
			s.add(paths, true)
		}
	}

	var generator struct {
		OutputOptions struct {
			Pending []string `yaml:"exclude-operation-ids"`
		} `yaml:"output-options"`
	}
	s.decode("operations.yaml", &generator)
	s.pending = generator.OutputOptions.Pending
}

func (s *FireflyCommandsSuite) decode(name string, target any) {
	s.T().Helper()
	data, err := fs.ReadFile(os.DirFS(apiDir), name)
	s.Require().NoError(err)
	s.Require().NoError(yaml.Unmarshal(data, target))
}

// add records the operations of paths. Only the keys that are methods hold an operation.
func (s *FireflyCommandsSuite) add(paths pathMap, overlay bool) {
	s.T().Helper()
	for path, item := range paths {
		for _, method := range []string{"get", "put", "post", "delete", "patch"} {
			node, ok := item[method]
			if !ok {
				continue
			}
			var operation map[string]yaml.Node
			s.Require().NoError(node.Decode(&operation))
			id := operation["operationId"].Value
			s.Require().NotEmpty(id, "%s %s", method, path)
			s.NotContains(s.operations, id, "duplicate operation ID")
			s.operations[id] = specOperation{route: strings.ToUpper(method) + " " + path, overlay: overlay}
		}
	}
}

// line returns the golden line of a command.
func (s *FireflyCommandsSuite) line(spec *cli.OperationSpec) string {
	s.T().Helper()
	operation, ok := s.operations[spec.OperationID]
	s.Require().True(ok, "operation %s is not in the spec", spec.OperationID)

	command := make([]string, 0, len(spec.Args)+2)
	command = append(command, spec.Group, spec.Verb)
	for _, arg := range spec.Args {
		command = append(command, "<"+arg.Name+">")
	}
	flags := make([]string, 0, len(spec.Params))
	for _, param := range spec.Params {
		flags = append(flags, "--"+param.Flag)
	}
	var notes []string
	if _, ok := handler.FireflyVerbOverrides()[spec.OperationID]; ok {
		notes = append(notes, "override")
	}
	if operation.overlay {
		notes = append(notes, "overlay")
	}

	return strings.Join([]string{
		strings.Join(command, " "), strings.Join(flags, " "), spec.OperationID, operation.route, strings.Join(notes, ","),
	}, "\t")
}

func (s *FireflyCommandsSuite) TestGolden() {
	s.Run("the commands match the golden file", func() {
		lines := make([]string, 0, len(s.specs)+1)
		for i := range s.specs {
			lines = append(lines, s.line(&s.specs[i]))
		}
		slices.SortFunc(lines, func(a, b string) int {
			commandA, _, _ := strings.Cut(a, "\t")
			commandB, _, _ := strings.Cut(b, "\t")

			return strings.Compare(commandA, commandB)
		})
		got := strings.Join(append([]string{goldenHeader}, lines...), "\n") + "\n"

		if flag.Lookup(updateFlag).Value.String() == "true" {
			s.Require().NoError(os.MkdirAll(filepath.Dir(goldenFile), 0o750))
			s.Require().NoError(os.WriteFile(goldenFile, []byte(got), 0o600))
		}

		want, err := os.ReadFile(goldenFile)
		s.Require().NoError(err)
		s.Equal(string(want), got, "run this test with -update and review the diff")
	})
}

func (s *FireflyCommandsSuite) TestNames() {
	s.Run("no two operations share a command", func() {
		seen := map[string]string{}
		for i := range s.specs {
			spec := &s.specs[i]
			name := spec.Group + " " + spec.Verb
			s.Empty(seen[name], "%s is also %s", name, spec.OperationID)
			seen[name] = spec.OperationID
		}
	})

	s.Run("no operation has two equal flags or one that the CLI uses itself", func() {
		for i := range s.specs {
			spec := &s.specs[i]
			seen := map[string]bool{
				"batch": true, "print-fields": true, "dry-run": true, "yes": true, "h": true, "help": true,
			}
			for _, param := range spec.Params {
				s.False(seen[param.Flag], "%s %s --%s", spec.Group, spec.Verb, param.Flag)
				seen[param.Flag] = true
			}
		}
	})
}

// accepts tells whether the command of spec knows flag, and requires that its help says the same.
func (s *FireflyCommandsSuite) accepts(spec *cli.OperationSpec, flagName string) bool {
	s.T().Helper()
	_, err := config.LoadOperation(spec.Group, []string{spec.Verb, flagName}, s.specs)
	accepted := !errors.Is(err, apperror.ErrInvalidFlag)
	var help bytes.Buffer
	config.CLIUsage(s.specs)(&help, spec.Group, spec.Verb)
	s.Equal(accepted, strings.Contains(help.String(), "\n  "+flagName+"\n"), "help %s %s", spec.Group, spec.Verb)

	return accepted
}

// TestSafetyFlags goes through all operations, so that a new one cannot change something without a dry run.
func (s *FireflyCommandsSuite) TestSafetyFlags() {
	s.Run("every operation that changes something has --dry-run, and no other one", func() {
		for i := range s.specs {
			spec := &s.specs[i]
			route := s.operations[spec.OperationID].route
			acts := !strings.HasPrefix(route, "GET ") ||
				slices.Contains([]string{"getCron", "testNotification"}, spec.OperationID)

			s.Equal(acts, spec.Changes, route)
			s.Equal(acts, s.accepts(spec, "--dry-run"), route)
		}
	})

	s.Run("only the operations that delete in bulk have --yes", func() {
		var confirmed []string
		for i := range s.specs {
			spec := &s.specs[i]
			s.Equal(spec.Confirm, s.accepts(spec, "--yes"), spec.OperationID)
			if spec.Confirm {
				confirmed = append(confirmed, spec.OperationID)
			}
		}
		s.Equal([]string{"destroyData", "purgeData", "deleteUser"}, confirmed)
	})
}

// TestSwitchesAreNoValues requires that every flag in the help that does not come from the API is refused in the place
// of a value, so that a new switch is not forgotten there.
func (s *FireflyCommandsSuite) TestSwitchesAreNoValues() {
	entry := regexp.MustCompile(`(?m)^ {2}--([a-z-]+)$`)
	switches := map[string]bool{}
	for i := range s.specs {
		spec := &s.specs[i]
		var help bytes.Buffer
		config.CLIUsage(s.specs)(&help, spec.Group, spec.Verb)
		_, flags, _ := strings.Cut(help.String(), "\nFlags:\n")
		for _, match := range entry.FindAllStringSubmatch(flags, -1) {
			if !slices.ContainsFunc(spec.Params, func(p cli.ParamSpec) bool { return p.Flag == match[1] }) {
				switches[match[1]] = true
			}
		}
	}
	s.Subset(slices.Collect(maps.Keys(switches)), []string{"batch", "print-fields", "dry-run", "yes"})
	for name := range switches {
		_, err := config.LoadOperation("accounts", []string{"list", "--limit", "--" + name}, s.specs)
		s.Require().ErrorIs(err, apperror.ErrInvalidFlag, name)
	}

	inv, err := config.LoadOperation("rules", []string{"fire", "--start=2026-01-01", "--dry-run", "5"}, s.specs)
	s.Require().NoError(err, "the value of --start is there")
	s.True(inv.DryRun)
	s.Equal([]string{"2026-01-01"}, inv.Query["start"])
	s.Equal([]string{"5"}, inv.Args)
}

// TestGlobalFlags keeps the names of the global flags free: behind the command, a global flag gets a hint of its own.
// The parser knows its name there, and panics if a flag of the operation has the same one.
func (s *FireflyCommandsSuite) TestGlobalFlags() {
	global := config.GlobalFlags()
	s.Equal([]string{"config", "log-level", "log-format", "url", "token", "timeout", "read-only"}, global)
	for i := range s.specs {
		spec := &s.specs[i]
		for _, param := range spec.Params {
			s.NotContains(global, param.Flag, "%s %s", spec.Group, spec.Verb)
		}
	}
}

func (s *FireflyCommandsSuite) TestCompleteness() {
	s.Run("every operation is either a command or pending", func() {
		enabled := make([]string, 0, len(s.specs))
		for i := range s.specs {
			spec := &s.specs[i]
			enabled = append(enabled, spec.OperationID)
		}
		for id := range s.operations {
			s.NotEqual(slices.Contains(enabled, id), slices.Contains(s.pending, id),
				"%s must be in the operation table or in exclude-operation-ids, not in both", id)
		}
	})

	s.Run("no operation is pending", func() {
		s.Empty(s.pending, "every operation of the API is a command")
	})
}

func TestFireflyCommandsSuite(t *testing.T) {
	suite.Run(t, new(FireflyCommandsSuite))
}
