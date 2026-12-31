//go:build unit

package compose_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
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
	"github.com/mspoeri/fireflyiii-cli/internal/adapter/firefly"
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
	s.specs = handler.FireflySpecs(firefly.Operations())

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
				"all": true, "batch": true, "print-fields": true, "dry-run": true, "yes": true, "h": true, "help": true,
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

// TestAllFlag goes through all operations: --page and --all go together, because the overlay removes --page from the
// operations that answer with one entry.
func (s *FireflyCommandsSuite) TestAllFlag() {
	for i := range s.specs {
		spec := &s.specs[i]
		paged := slices.ContainsFunc(spec.Params, func(p cli.ParamSpec) bool { return p.Name == "page" })
		all := s.accepts(spec, "--all")
		s.Equal(paged, all, spec.OperationID)
		s.Equal(all, spec.Paged, spec.OperationID)
		s.False(all && spec.Changes, spec.OperationID)
	}
}

// example returns the example line for --batch in the help of spec, or an empty string without --batch. It requires
// that no other line of the help has a brace.
func (s *FireflyCommandsSuite) example(spec *cli.OperationSpec) string {
	s.T().Helper()
	const entry = "\n  --batch\n        read NDJSON request envelopes from the inputs, one request per line\n" +
		"        example"
	var help bytes.Buffer
	config.CLIUsage(s.specs)(&help, spec.Group, spec.Verb)
	before, after, found := strings.Cut(help.String(), entry)
	line, after, _ := strings.Cut(after, "\n")
	label := ": "
	if spec.Body == cli.BodyJSON {
		label = ", Firefly III can require more fields: "
	}
	line, labelled := strings.CutPrefix(line, label)
	s.Equal(found, labelled, spec.OperationID)
	s.Equal(spec.Batch(), found, spec.OperationID)
	s.NotContains(before+after, "{", spec.OperationID)

	return line
}

// batchOutput is the output line of a batch.
type batchOutput struct {
	Result string `json:"result"`
	Error  string `json:"error"`
}

// runBatch runs the command of spec with --batch and line as its input, as a dry run if there is one, and returns the
// result of the line. The server answers every request with an empty object of the first type that the command accepts.
func (s *FireflyCommandsSuite) runBatch(url string, spec *cli.OperationSpec, line string) batchOutput {
	s.T().Helper()
	args := []string{"--url", url, "--token", "t", spec.Group, spec.Verb, "--batch"}
	if spec.Changes {
		args = append(args, "--dry-run")
	}
	var out bytes.Buffer
	err := compose.RunCLI(s.T().Context(), &compose.CLIProcess{
		Args: args, LookupEnv: func(string) (string, bool) { return "", false },
		Stdin: strings.NewReader(line), Stdout: &out, Stderr: io.Discard,
	})
	var output batchOutput
	s.Require().NoError(json.Unmarshal(out.Bytes(), &output), "%s: %s", spec.OperationID, line)
	s.Equal(output.Error != "", err != nil, "%s: %s", spec.OperationID, line)

	return output
}

// refusedExamples returns the operations whose example is refused, with the error. If somebody replaces only the ID in
// it, or nothing, it would delete data, grant a right, book a transaction or run rules. An example
// with a date in the path is refused too.
func refusedExamples() map[string]string {
	const noDay = `query date: invalid value "0000-00-00", this day does not exist`
	const noDate = `path date: invalid value "<date>", expected a date YYYY-MM-DD`
	const noAccount = `query accounts[]: invalid value "<accounts[]>", expected integer`

	return map[string]string{
		"destroyData":                 `query objects: invalid value "<objects>", expected one of `,
		"updateUser":                  "blocked: expected boolean, got string",
		"triggerRecurrenceRecurrence": noDay,
		"getCron":                     noDay,
		"fireRule":                    noAccount,
		"fireRuleGroup":               noAccount,
		"validateActionExpression":    "every expression valid",
		"listExchangeRatesByCurrency": "no code for it",
		"deleteSpecificCurrencyExchangeRateOnDate": noDate,
		"storeCurrencyExchangeRatesByDate":         noDate,
		"updateCurrencyExchangeRateByDate":         noDate,
	}
}

// requirePlaceholders requires that the arguments of an example that changes something name no object.
func (s *FireflyCommandsSuite) requirePlaceholders(spec *cli.OperationSpec, line string) {
	s.T().Helper()
	var parts struct {
		Path map[string]string `json:"path"`
		Body any               `json:"body"`
	}
	s.Require().NoError(json.Unmarshal([]byte(line), &parts))
	const unknownID = "999999999"
	for name, value := range parts.Path {
		s.Contains([]string{"<" + name + ">", unknownID}, value, spec.OperationID)
	}
	for _, id := range regexp.MustCompile(`"(?:id|\w+_id)":"?([^",}]*)`).FindAllStringSubmatch(line, -1) {
		s.Equal(unknownID, id[1], spec.OperationID)
	}
	if len(spec.Args) > 0 {
		s.requireBlank(spec.OperationID, parts.Body)
	}
	if spec.OperationID == "storePreference" { // replaces the preference of that name
		s.Contains(line, `"name":"<name>"`)
	}
}

// requireBlank requires that value, or every value in it, is a placeholder, a date or an ID that no object has.
func (s *FireflyCommandsSuite) requireBlank(operation string, value any) {
	s.T().Helper()
	switch v := value.(type) {
	case nil: // no body
	case map[string]any:
		for _, inner := range v {
			s.requireBlank(operation, inner)
		}
	case []any:
		for _, inner := range v {
			s.requireBlank(operation, inner)
		}
	default:
		s.Regexp(`^(<\w+>|2026-01-(01|31)|999999999)$`, fmt.Sprintf("%v", v), operation)
	}
}

// TestBatchExamples goes through all operations, so that the help of a new one cannot show a line that it refuses.
func (s *FireflyCommandsSuite) TestBatchExamples() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accepted, _, _ := strings.Cut(r.Header.Get("Accept"), ",")
		w.Header().Set("Content-Type", accepted)
		// Some requests come after a lookup of a list, which must not be empty.
		fmt.Fprint(w, `{"data":[{"id":"1","attributes":{"link_type_id":"1"}}],"meta":{"pagination":`+
			`{"total":1,"count":1,"per_page":50,"current_page":1,"total_pages":1}}}`)
	}))
	defer server.Close()
	count, refused := 0, refusedExamples()
	for i := range s.specs {
		spec := &s.specs[i]
		line := s.example(spec)
		if line == "" {
			continue
		}
		count++
		s.LessOrEqual(len(line), 300, spec.OperationID)

		output := s.runBatch(server.URL, spec, line)
		switch {
		case refused[spec.OperationID] != "":
			s.Equal("invalid", output.Result, spec.OperationID)
			s.Contains(output.Error, refused[spec.OperationID], spec.OperationID)
			delete(refused, spec.OperationID)
		case spec.Changes:
			s.Equal("planned", output.Result, "%s: %s: %s", spec.OperationID, line, output.Error)
		default:
			s.Equal("ok", output.Result, "%s: %s: %s", spec.OperationID, line, output.Error)
		}
		if spec.Changes {
			s.requirePlaceholders(spec, line)
		}

		s.requireParts(spec, line)
	}
	s.Positive(count)
	s.Empty(refused, "every operation of the list has been tested")
}

// requireParts requires that the example line has the parts that spec uses and no empty one. The check of the operation
// has already refused unknown and missing names.
func (s *FireflyCommandsSuite) requireParts(spec *cli.OperationSpec, line string) {
	s.T().Helper()
	var parts map[string]map[string]any
	s.Require().NoError(json.Unmarshal([]byte(line), &parts))
	for part, used := range map[string]bool{
		"path": len(spec.Args) > 0, "query": len(spec.Params) > 0, "body": spec.Body == cli.BodyJSON,
	} {
		value, given := parts[part]
		s.Equal(used, given, "%s: %s of %s", spec.OperationID, part, line)
		if used {
			s.NotEmpty(value, "%s: %s of %s", spec.OperationID, part, line)
		}
	}
	required, period := 0, 0
	for _, param := range spec.Params {
		if param.Required {
			required++
			s.Contains(parts["query"], param.Name, spec.OperationID)
		}
		if param.Name == "start" || param.Name == "end" {
			period++
		}
	}
	switch {
	case required > 0:
		s.Len(parts["query"], required, "%s: %s", spec.OperationID, line)
	case period == len(spec.Params):
		s.Len(parts["query"], period, "%s: %s", spec.OperationID, line)
	default:
		s.Len(parts["query"], 1, "%s: %s", spec.OperationID, line)
	}
}

// TestSwitchesAreNoValues requires that every flag in the help that does not come from the API is refused in the place
// of a value, so that a new switch is not forgotten there.
func (s *FireflyCommandsSuite) TestSwitchesAreNoValues() {
	entry := regexp.MustCompile(`(?m)^ {2}--([a-z-]+)$`)
	switches := map[string]bool{}
	specs := slices.Concat(s.specs, handler.ToolSpecs())
	for i := range specs {
		spec := &specs[i]
		var help bytes.Buffer
		config.CLIUsage(specs)(&help, spec.Group, spec.Verb)
		_, flags, _ := strings.Cut(help.String(), "\nFlags:\n")
		for _, match := range entry.FindAllStringSubmatch(flags, -1) {
			if !slices.ContainsFunc(spec.Params, func(p cli.ParamSpec) bool { return p.Flag == match[1] }) {
				switches[match[1]] = true
			}
		}
	}
	s.Subset(slices.Collect(maps.Keys(switches)), []string{"all", "batch", "print-fields", "dry-run", "yes"})
	for name := range switches {
		for _, args := range [][]string{
			{"accounts", "list", "--limit", "--" + name},
			{"tools", "link-transactions", "1", "2", "--type", "--" + name},
		} {
			_, err := config.LoadOperation(args[0], args[1:], specs)
			s.Require().ErrorIs(err, apperror.ErrInvalidFlag, args)
			s.Require().ErrorContains(err, "flag needs an argument", args)
		}
	}

	inv, err := config.LoadOperation("rules", []string{"fire", "--start=2026-01-01", "--dry-run", "5"}, s.specs)
	s.Require().NoError(err, "the value of --start is there")
	s.True(inv.DryRun)
	s.Equal([]string{"2026-01-01"}, inv.Query["start"])
	s.Equal([]string{"5"}, inv.Args)
}

// TestGlobalFlags keeps the names of the global flags free: behind the command, a global flag gets a hint of its own.
// The parser knows its name there, and a flag of the operation with the same one would replace it without an error.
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

// TestTools checks the commands outside the API, which the golden file does not list.
func (s *FireflyCommandsSuite) TestTools() {
	api := slices.Clone(s.specs)
	tools := handler.ToolSpecs()
	s.Require().NotEmpty(tools)

	s.Run("no group of the API is called tools", func() {
		for i := range api {
			s.NotEqual("tools", api[i].Group, api[i].OperationID)
		}
	})

	s.Run("every tool has --dry-run if its operation changes something, and no other switch", func() {
		s.specs = tools
		defer func() { s.specs = api }()
		for i := range tools {
			tool := &tools[i]
			s.Equal("tools", tool.Group)
			at := slices.IndexFunc(api, func(o cli.OperationSpec) bool { return o.OperationID == tool.OperationID })
			s.Require().GreaterOrEqual(at, 0, "%s is no operation", tool.OperationID)
			s.Equal(api[at].Changes, tool.Changes, tool.Verb)
			s.Equal(tool.Changes, s.accepts(tool, "--dry-run"), tool.Verb)
			s.False(tool.Batch(), tool.Verb)
			s.False(s.accepts(tool, "--print-fields"), tool.Verb)
			s.False(tool.Paged, tool.Verb)
			s.False(s.accepts(tool, "--all"), tool.Verb)
			s.Equal(tool.Confirm, s.accepts(tool, "--yes"), tool.Verb)
			for _, param := range tool.Params {
				s.NotContains(config.GlobalFlags(), param.Flag, tool.Verb)
				s.Equal(param.Flag, param.Name, "a tool has no batch query keys")
			}
		}
	})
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
