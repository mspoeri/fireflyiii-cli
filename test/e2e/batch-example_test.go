//go:build e2e

package e2e_test

import (
	"slices"
	"strings"
)

// BatchExampleSuite covers the example line for `--batch` in the help of a command, which a user can copy.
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
	entry := slices.Index(lines, helpIndent+"--batch")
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
