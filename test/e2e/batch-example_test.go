//go:build e2e

package e2e_test

import (
	"maps"
	"slices"
	"strings"
)

// BatchExampleSuite covers the example line for `--batch` in the help of a command: a user can copy it, and the
// command accepts it. The commands of the tests stand for the kinds of commands.
type BatchExampleSuite struct {
	groupSuite
}

// example returns the JSON of the example line in the help of `ff3 group verb`. It is the only line of the help with a
// brace and belongs to the entry of `--batch`. The JSON goes from the first `{` of the line to its last `}`; what is
// around it does not matter.
func (s *BatchExampleSuite) example(group, verb string) string {
	s.T().Helper()

	res := s.run(s.env.shared, "help", group, verb)
	s.Require().Zero(res.exitCode, "exit code; stderr:\n%s", res.stderr)
	lines := strings.Split(res.stdout, "\n")
	entry := slices.Index(lines, helpIndent+batchFlag().entry)
	s.Require().NotEqual(-1, entry, "no --batch in the help:\n%s", res.stdout)
	var found []string
	for _, line := range lines[entry+1:] {
		if !strings.HasPrefix(line, helpDetail) {
			break
		}
		if strings.Contains(line, "{") {
			found = append(found, line)
		}
	}
	s.Require().Len(found, 1, "example lines of --batch in the help:\n%s", res.stdout)
	s.Require().Equal(strings.Count(found[0], "{"), strings.Count(res.stdout, "{"), "braces in another line:\n%s",
		res.stdout)
	first, last := strings.Index(found[0], "{"), strings.LastIndex(found[0], "}")
	s.Require().Less(first, last, "no JSON object in the example line %q", found[0])

	return found[0][first : last+1]
}

// keys returns the sorted keys of the object v.
func (s *BatchExampleSuite) keys(v any) []string {
	s.T().Helper()

	obj, ok := v.(map[string]any)
	s.Require().True(ok, "not an object: %v", v)

	return slices.Sorted(maps.Keys(obj))
}

// exampleCase is a command and the parts that its example must have. The example has no other part.
type exampleCase struct {
	group, verb string
	// path are the names of the arguments, sorted.
	path []string
	// query tells whether the command has flags of the API, and required are the keys of the required ones.
	query    bool
	required []string
	// body tells whether the command takes JSON.
	body bool
}

// requireParts requires that the JSON example has exactly the parts of c, none of them empty.
func (s *BatchExampleSuite) requireParts(c exampleCase, example string) {
	s.T().Helper()

	envelope := s.decodeJSON([]byte(example))
	parts := []string{}
	if c.body {
		parts = append(parts, "body")
	}
	if len(c.path) > 0 {
		parts = append(parts, "path")
	}
	if c.query {
		parts = append(parts, "query")
	}
	s.Require().ElementsMatch(parts, s.keys(envelope), "parts of the example %s", example)
	if len(c.path) > 0 {
		s.Equal(c.path, s.keys(s.field(envelope, "path")), "path of the example %s", example)
	}
	if c.query {
		query := s.keys(s.field(envelope, "query"))
		s.NotEmpty(query, "query of the example %s", example)
		s.Subset(query, c.required, "required query keys of the example %s", example)
	}
	if c.body {
		s.NotEmpty(s.field(envelope, "body"), "body of the example %s", example)
	}
}

// TestChanges feeds the example to the command with --batch --dry-run, without address and token, so nothing is sent.
func (s *BatchExampleSuite) TestChanges() {
	for kind, c := range map[string]exampleCase{
		"only a path": {group: "accounts", verb: "delete", path: []string{"id"}},
		"a path of several arguments": {
			group: "exchange-rates", verb: "delete-pair", path: []string{"from", "to"},
		},
		"only an optional query": {group: "batch", verb: "finish", query: true},
		"a required query that is JSON": {
			group: "data", verb: "bulk-update-transactions", query: true, required: []string{"query"},
		},
		"only a body":        {group: "categories", verb: "store", body: true},
		"a body with a list": {group: "transactions", verb: "store", body: true},
		"a path and a body":  {group: "accounts", verb: "update", path: []string{"id"}, body: true},
		"a path and a body of free keys": {
			group: "exchange-rates", verb: "store-by-pair", path: []string{"from", "to"}, body: true,
		},
		"none of the parts": {group: "data", verb: "purge"},
	} {
		s.Run(c.group+" "+c.verb+" has "+kind, func() {
			example := s.example(c.group, c.verb)
			s.requireParts(c, example)

			res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{stdin: example + "\n"},
				c.group, c.verb, "--batch", dryRun)

			s.Require().Zero(res.exitCode, "exit code for %s; stdout:\n%s\nstderr:\n%s", example, res.stdout, res.stderr)
			s.Equal([]batchLine{plannedLine(1)}, s.batch(res))
			for _, name := range c.path {
				want := "<" + name + ">"
				if name == "id" {
					want = unknownID
				}
				s.Equal(want, s.str(s.decodeJSON([]byte(example)), "path", name), "a real object could be changed")
			}
		})
	}
}

// TestPlaceholder covers the commands that would do harm if a user replaces only the ID of the example, or nothing:
// they delete everything of a kind, book a transaction, run a rule, or make a user an owner. ff3 refuses
// the example, and one with a date in the path too.
func (s *BatchExampleSuite) TestPlaceholder() {
	for reason, c := range map[string]exampleCase{
		`query objects: invalid value "<objects>", expected one of `: {
			group: "data", verb: "destroy", query: true, required: []string{"objects"},
		},
		`query date: invalid value "0000-00-00", `: {
			group: "recurrences", verb: "trigger", path: []string{"id"}, query: true, required: []string{"date"},
		},
		`query accounts[]: invalid value "<accounts[]>", `: {
			group: "rules", verb: "fire", path: []string{"id"}, query: true,
		},
		`path date: invalid value "<date>", `: {
			group: "exchange-rates", verb: "delete-on-date", path: []string{"date", "from", "to"},
		},
		"blocked: expected boolean, got string": {group: "users", verb: "update", path: []string{"id"}, body: true},
	} {
		s.Run(c.group+" "+c.verb+" refuses its example", func() {
			example := s.example(c.group, c.verb)
			s.requireParts(c, example)

			res := runContainer(s.T(), image(s.T(), envCLIImage), containerOptions{stdin: example + "\n"},
				c.group, c.verb, "--batch", dryRun)

			s.Require().Equal(1, res.exitCode, res.stderr)
			lines := s.batch(res)
			s.Require().Len(lines, 1, res.stdout)
			s.Equal("invalid", lines[0].Result)
			s.Contains(lines[0].Error, reason)
		})
	}

	s.Run("users update names no role", func() {
		s.Equal("<role>", s.str(s.decodeJSON([]byte(s.example("users", "update"))), "body", "role"))
	})
}

// TestOnlyThePathReplaced sends examples in which only the path names real objects, as a user in a hurry does. The
// placeholders in the body must not become a rate or an amount.
func (s *BatchExampleSuite) TestOnlyThePathReplaced() {
	shared := s.env.shared
	budget := s.str(s.apiStore(shared, "/v1/budgets", `{"name":"e2e budget `+randomSuffix()+`"}`), "id")
	for name, tc := range map[string]struct {
		group, verb string
		replace     []string
	}{
		"the rates of a pair": {"exchange-rates", "store-by-pair", []string{"<from>", "EUR", "<to>", "USD"}},
		"the rates of a day": {
			"exchange-rates", "store-by-date", []string{"<date>", "2026-01-31", "<from>", "EUR"},
		},
		"the limit of a budget": {"budgets", "store-limit", []string{unknownID, budget}},
	} {
		s.Run(tc.group+" "+tc.verb+" does not store "+name, func() {
			example := strings.NewReplacer(tc.replace...).Replace(s.example(tc.group, tc.verb))

			res := s.runWith(shared, cliInput{stdin: example + "\n"}, tc.group, tc.verb, "--batch")

			lines := s.batch(res)
			s.Require().Len(lines, 1, "stderr:\n%s", res.stderr)
			s.Equal("failed", lines[0].Result, "%s: %s", example, res.stdout)
			s.Equal("rejected", lines[0].Kind, "%s: %s", example, res.stdout)
		})
	}
}

// TestReads feeds the example to commands without --dry-run. They only read, so the request is really sent. Whether the
// server finds something depends on the values of the example; the line must only be valid and get an answer.
func (s *BatchExampleSuite) TestReads() {
	for kind, c := range map[string]exampleCase{
		"none of the parts":      {group: "about", verb: "get"},
		"only an optional query": {group: "accounts", verb: "list", query: true},
		"a required query": {
			group: "insight", verb: "expense-asset", query: true, required: []string{"end", "start"},
		},
		"only a path":                  {group: "attachments", verb: "get", path: []string{"id"}},
		"a path and an optional query": {group: "accounts", verb: "get", path: []string{"id"}, query: true},
	} {
		s.Run(c.group+" "+c.verb+" has "+kind, func() {
			example := s.example(c.group, c.verb)
			s.requireParts(c, example)

			res := s.runWith(s.env.shared, cliInput{stdin: example + "\n"}, c.group, c.verb, "--batch")

			lines := s.batch(res)
			s.Require().Len(lines, 1, "stderr:\n%s", res.stderr)
			s.Contains([]string{"ok", "failed"}, lines[0].Result, "%s: %s", example, lines[0].Error)
		})
	}
}

func (s *BatchExampleSuite) TestWithoutBatch() {
	for _, command := range [][]string{{"data", "export-tags"}, {"attachments", "upload"}} {
		s.Run(strings.Join(command, " ")+" has no --batch and no example", func() {
			res := s.run(s.env.shared, append([]string{"help"}, command...)...)

			s.Require().Zero(res.exitCode, res.stderr)
			s.NotContains(res.stdout, "--batch")
			s.NotContains(res.stdout, "{")
		})
	}
}
