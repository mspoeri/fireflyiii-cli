//go:build e2e

package e2e_test

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	"go.yaml.in/yaml/v3"
)

const (
	specFile       = "api/firefly-iii/v1.yaml"
	overlayFile    = "api/firefly-iii/overlay.yaml"
	operationsFile = "api/firefly-iii/operations.yaml"
	goldenFile     = "cmd/internal/compose/testdata/commands.golden"

	// inputHint and goldenHint say how to get a missing file of the ones above back.
	inputHint  = "it is an input of `make generate`, restore it from git"
	goldenHint = "write it with go test -tags unit -run TestFireflyCommandsSuite ./cmd/internal/compose/ -update"

	// goldenHeader is the first line of goldenFile.
	goldenHeader = "# command\tflags\toperation id\tmethod and path\tnote"

	// noServerMethod is the operation whose route names a controller method that Firefly III does not have, so the
	// server lists no parameters for it.
	noServerMethod = "listExchangeRatesByCurrency"
)

// DriftSuite compares the API that Firefly III serves with the spec, the overlay and the golden command list. It only
// reads from the shared instance. TestFirefly calls its two checks as subtests of their own, so that a run can select
// them by name; that is why they are not suite test methods.
type DriftSuite struct {
	suite.Suite

	env *fireflyEnv
}

// overlayAction is an action of the overlay file.
type overlayAction struct {
	Target string    `yaml:"target"`
	Update yaml.Node `yaml:"update"`
	Remove bool      `yaml:"remove"`
}

// goldenCommand is a line of the golden command list.
type goldenCommand struct {
	// name is `<group> <verb>`.
	name string
	// flags are the query flags with their dashes.
	flags []string
	// operation is the operation id.
	operation string
	// route is `METHOD /v1/path` with the parameter names of the spec.
	route string
}

// ignoredFlags are flags of a command that the server does not read, with the reason why the command has them anyway.
type ignoredFlags struct {
	command string
	flags   []string
	reason  string
}

// knownIgnored returns the flags that the server is known to ignore (docs/firefly-iii-api.md, "Ignored query
// parameters").
func knownIgnored() []ignoredFlags {
	return []ignoredFlags{
		{"exchange-rates get", []string{"--limit", "--page"}, "single object; nothing to page"},
		{"exchange-rates get-on-date", []string{"--limit", "--page"}, "single object; nothing to page"},
		{"tags get", []string{"--limit", "--page"}, "single object; nothing to page"},
		{"search accounts", []string{"--limit", "--page"}, "the server ignores them"},
		{"rule-groups test", []string{"--limit"}, "the server ignores it: one page with per_page 31337"},
		{"rule-groups test", []string{"--search-limit", "--triggered-limit"}, "not read by the action (static check)"},
	}
}

// notServed returns the operations of the spec that the server no longer serves, as `METHOD /v1/path`. An entry needs
// a comment with the reason and the server version (docs/firefly-iii-api.md, "Handling a new difference").
func notServed() []string {
	return []string{}
}

// routeMethods returns the keys of a path item that are operations; its other keys, such as parameters, are not.
func routeMethods() []string {
	return []string{"get", "put", "post", "delete", "patch"}
}

// normalRoute returns method and path in the form in which spec, golden and server routes are compared: without /api
// and with {} for every path parameter.
func normalRoute(method, path string) string {
	path = strings.TrimPrefix(path, "/api")

	return strings.ToUpper(method) + " " + regexp.MustCompile(`\{[^}]*\}`).ReplaceAllString(path, "{}")
}

// read returns the content of the repository file. A missing file fails the test with one line that ends with hint.
func (s *DriftSuite) read(file, hint string) []byte {
	s.T().Helper()

	data, err := fs.ReadFile(os.DirFS("../.."), file)
	if errors.Is(err, fs.ErrNotExist) {
		s.T().Fatalf("%s not found; %s", file, hint)
	}
	s.Require().NoError(err)

	return data
}

// fail reports the findings, one per line, if there are any.
func (s *DriftSuite) fail(findings []string) {
	s.T().Helper()

	if len(findings) > 0 {
		s.T().Error(strings.Join(findings, "\n"))
	}
}

// pathRoutes returns the normalised routes of a path map, and whether node is one: a mapping from paths to path items.
func pathRoutes(node *yaml.Node) ([]string, bool) {
	if node.Kind != yaml.MappingNode || len(node.Content) == 0 {
		return nil, false
	}

	var routes []string
	for i := 0; i < len(node.Content); i += 2 {
		path, item := node.Content[i].Value, node.Content[i+1]
		if !strings.HasPrefix(path, "/") || item.Kind != yaml.MappingNode {
			return nil, false
		}
		for j := 0; j < len(item.Content); j += 2 {
			if method := item.Content[j].Value; slices.Contains(routeMethods(), method) {
				routes = append(routes, normalRoute(method, path))
			}
		}
	}

	return routes, true
}

// overlayRoutes returns the normalised routes that the action adds, or the rule it breaks (docs/firefly-iii-api.md,
// "Rules for the overlay"). Only a path map at $.paths adds routes, so that an action can neither add nor delete an
// operation unseen.
func overlayRoutes(action *overlayAction) ([]string, string) {
	root := regexp.MustCompile(`^\$\.(?:paths|components)(?:$|[.\[])`).FindString(action.Target)
	if root == "" {
		return nil, "the target must start with $.paths or $.components"
	}
	below, found := strings.CutPrefix(action.Target, "$.paths")
	if !found {
		return nil, ""
	}
	if below == "" {
		if action.Remove {
			return nil, "a remove at $.paths is forbidden"
		}
		routes, ok := pathRoutes(&action.Update)
		if !ok {
			return nil, "the update at $.paths is not a path map"
		}

		return routes, ""
	}

	path := regexp.MustCompile(`^\['[^']+'\]`).FindString(below)
	if path == "" {
		return nil, "the path must be written as $.paths['<path>'], without wildcard or filter"
	}
	below = below[len(path):]
	if below == "" {
		return nil, "an action on a path item is forbidden; add operations as a path map at $.paths"
	}
	method := regexp.MustCompile(`^\.(?:get|put|post|delete|patch)(?:$|[.\[])`).FindString(below)
	if method == "" {
		return nil, "the method must be written as .get, .put, .post, .delete or .patch, without wildcard or filter"
	}
	if method == below {
		return nil, "an action on an operation is forbidden; add operations as a path map at $.paths"
	}

	return nil, ""
}

// TestOverlayRules checks overlayRoutes, which TestFirefly/spec-routes applies to the overlay of the repository, on
// single actions. It needs neither that file nor an instance.
func TestOverlayRules(t *testing.T) {
	const (
		pathMap = "update: {'/v1/x/{id}': {summary: x, get: {}, post: {}}}"
		update  = "update: {x: y}"
		remove  = "remove: true"

		rootRule   = "the target must start with $.paths or $.components"
		pathRule   = "the path must be written as $.paths['<path>'], without wildcard or filter"
		methodRule = "the method must be written as .get, .put, .post, .delete or .patch, without wildcard or filter"
		itemRule   = "an action on a path item is forbidden; add operations as a path map at $.paths"
		opRule     = "an action on an operation is forbidden; add operations as a path map at $.paths"
		mapRule    = "the update at $.paths is not a path map"
	)
	for _, tc := range []struct {
		target, change string
		routes         []string
		rule           string
	}{
		{target: "$.paths", change: pathMap, routes: []string{"GET /v1/x/{}", "POST /v1/x/{}"}},
		{target: "$.paths['/v1/x'].get.parameters", change: update},
		{target: "$.paths['/v1/x'].get.parameters[?@.name=='a'].schema", change: remove},
		{target: "$.paths['/v1/x'].post.responses['204']", change: remove},
		{target: "$.components.schemas.X.properties", change: update},
		{target: "$.components.schemas.X.properties.a", change: remove},

		{target: "$", change: "update: {paths: {/v1/x: {get: {}}}}", rule: rootRule},
		{target: "$['paths']", change: pathMap, rule: rootRule},
		{target: "$..parameters", change: update, rule: rootRule},
		{target: "$.*", change: update, rule: rootRule},
		{target: "$[*]", change: update, rule: rootRule},
		{target: "$.info", change: update, rule: rootRule},
		{target: "$.pathsx", change: update, rule: rootRule},
		{target: "", change: update, rule: rootRule},

		{target: "$.paths", change: remove, rule: "a remove at $.paths is forbidden"},
		{target: "$.paths", change: "update: [x]", rule: mapRule},
		{target: "$.paths", change: update, rule: mapRule},
		{target: "$.paths[*].get.parameters", change: update, rule: pathRule},
		{target: "$.paths.*.get.parameters", change: update, rule: pathRule},
		{target: "$.paths..parameters", change: update, rule: pathRule},
		{target: "$.paths[?@.get].get.parameters", change: update, rule: pathRule},
		{target: "$.paths['/v1/x','/v1/y'].get.parameters", change: update, rule: pathRule},
		{target: "$.paths['/v1/x']", change: update, rule: itemRule},
		{target: "$.paths['/v1/x']", change: remove, rule: itemRule},
		{target: "$.paths['/v1/x'].get", change: update, rule: opRule},
		{target: "$.paths['/v1/x'].get", change: remove, rule: opRule},
		{target: "$.paths['/v1/x'][*].parameters", change: update, rule: methodRule},
		{target: "$.paths['/v1/x'].*.parameters", change: update, rule: methodRule},
		{target: "$.paths['/v1/x']..parameters", change: update, rule: methodRule},
		{target: "$.paths['/v1/x'].parameters", change: update, rule: methodRule},
	} {
		t.Run(tc.target+" with "+tc.change, func(t *testing.T) {
			var action overlayAction
			require.NoError(t, yaml.Unmarshal([]byte(tc.change), &action))
			action.Target = tc.target

			routes, rule := overlayRoutes(&action)

			assert.Equal(t, tc.rule, rule)
			assert.ElementsMatch(t, tc.routes, routes)
		})
	}
}

// specRoutes checks that the server serves exactly the routes of the spec and the overlay.
func (s *DriftSuite) specRoutes() {
	s.T().Helper()

	specData, overlayData := s.read(specFile, inputHint), s.read(overlayFile, inputHint)

	var spec struct {
		Paths yaml.Node `yaml:"paths"`
	}
	s.Require().NoError(yaml.Unmarshal(specData, &spec), specFile)
	listed, ok := pathRoutes(&spec.Paths)
	s.Require().True(ok, "%s: paths is not a path map", specFile)

	var overlay struct {
		Actions []overlayAction `yaml:"actions"`
	}
	s.Require().NoError(yaml.Unmarshal(overlayData, &overlay), overlayFile)
	s.Require().NotEmpty(overlay.Actions, "%s: no actions", overlayFile)
	var broken []string
	for i := range overlay.Actions {
		action := &overlay.Actions[i]
		added, rule := overlayRoutes(action)
		if rule != "" {
			broken = append(broken, fmt.Sprintf("overlay action %d (%s): %s", i+1, action.Target, rule))
		}
		listed = append(listed, added...)
	}

	expected, served := map[string]bool{}, map[string]bool{}
	for _, route := range listed {
		expected[route] = true
	}
	for _, route := range notServed() {
		method, path, _ := strings.Cut(route, " ")
		delete(expected, normalRoute(method, path))
	}
	for _, route := range s.env.shared.routes(s.T()) {
		method, path, _ := strings.Cut(route, " ")
		served[normalRoute(method, path)] = true
	}

	findings := missing(served, expected, "served, not in spec or overlay: ")
	findings = append(findings, missing(expected, served, "in spec or overlay, not served: ")...)
	s.fail(append(findings, broken...))
}

// missing returns the keys of have that want lacks, sorted and each after prefix.
func missing(have, want map[string]bool, prefix string) []string {
	var lines []string
	for key := range have {
		if !want[key] {
			lines = append(lines, prefix+key)
		}
	}
	slices.Sort(lines)

	return lines
}

// golden returns the commands of the golden file.
func (s *DriftSuite) golden() []goldenCommand {
	s.T().Helper()

	lines := strings.Split(strings.TrimSuffix(string(s.read(goldenFile, goldenHint)), "\n"), "\n")
	s.Require().Equal(goldenHeader, lines[0], "header of %s", goldenFile)
	commands := make([]goldenCommand, 0, len(lines)-1)
	for _, line := range lines[1:] {
		columns := strings.Split(line, "\t")
		s.Require().Len(columns, 5, "columns of the line %q in %s", line, goldenFile)
		words := strings.Fields(columns[0])
		s.Require().GreaterOrEqual(len(words), 2, "command of the line %q in %s", line, goldenFile)
		commands = append(commands, goldenCommand{
			name: words[0] + " " + words[1], flags: strings.Fields(columns[1]), operation: columns[2], route: columns[3],
		})
	}

	return commands
}

// pending returns the operation ids that have no command yet.
func (s *DriftSuite) pending() []string {
	s.T().Helper()

	var config struct {
		OutputOptions struct {
			Pending []string `yaml:"exclude-operation-ids"`
		} `yaml:"output-options"`
	}
	s.Require().NoError(yaml.Unmarshal(s.read(operationsFile, inputHint), &config), operationsFile)

	return config.OutputOptions.Pending
}

// specParams checks that the server reads every query flag of the enabled commands, except the known ignored ones.
func (s *DriftSuite) specParams() {
	s.T().Helper()

	commands := s.golden()
	s.Require().NotEmpty(commands, "%s lists no command", goldenFile)
	pending := s.pending()

	served := map[string]routeParams{}
	for _, route := range s.env.shared.params(s.T()) {
		served[normalRoute(route.Method, route.Path)] = route
	}
	ignored := map[string]bool{}
	for _, entry := range knownIgnored() {
		for _, flag := range entry.flags {
			ignored[entry.command+" "+flag] = true
		}
	}

	var findings []string
	enabled, unread := map[string]bool{}, map[string]bool{}
	for _, command := range commands {
		enabled[command.name] = true
		method, path, _ := strings.Cut(command.route, " ")
		route, found := served[normalRoute(method, path)]
		if !found {
			if command.operation != noServerMethod {
				findings = append(findings, command.name+": no server route for "+command.route)
			}
			// Nothing shows that the server reads the flags, so a known ignored one is not stale.
			for _, flag := range command.flags {
				unread[command.name+" "+flag] = true
			}

			continue
		}
		for _, flag := range command.flags {
			if slices.ContainsFunc(route.Keys, func(key string) bool { return keyFlag(key) == flag }) {
				continue
			}
			unread[command.name+" "+flag] = true
			if !ignored[command.name+" "+flag] {
				findings = append(findings, command.name+": "+flag+" is not read by "+route.Action)
			}
		}
	}

	findings = append(findings, s.stale(enabled, unread, len(pending) > 0)...)
	slices.Sort(findings)
	s.fail(findings)
}

// keyFlag returns the flag of the query parameter key.
func keyFlag(key string) string {
	return "--" + strings.ReplaceAll(strings.TrimSuffix(key, "[]"), "_", "-")
}

// stale returns a finding for every known ignored flag that is not in unread, the `<group> <verb> --<flag>` that the
// server does not read. The entry of a command that is not enabled is skipped as long as operations are pending.
func (s *DriftSuite) stale(enabled, unread map[string]bool, pending bool) []string {
	s.T().Helper()

	var findings []string
	for _, entry := range knownIgnored() {
		if !enabled[entry.command] && pending {
			s.T().Logf("known-ignored entry %s skipped: the command is not enabled yet", entry.command)

			continue
		}
		for _, flag := range entry.flags {
			if !unread[entry.command+" "+flag] {
				findings = append(findings, "known-ignored entry "+entry.command+" "+flag+" is stale")
			}
		}
	}

	return findings
}
