//go:build e2e

package e2e_test

import (
	"encoding/json"
	"flag"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

// neverAnswered returns the commands that Firefly III 6.7.25 never answers as they expect, so that no contract test can
// show a success: the server fails, or it does not have the route yet (docs/firefly-iii-api.md, "New, renamed and
// removed operations"). The contract test of the command expects the error; for the commands of currencies that is
// [CurrenciesSuite.TestListByCurrency]. An entry whose command succeeds is reported, so it goes when the server is
// fixed or has the route.
func neverAnswered() []string {
	return []string{
		"currencies list-available-budget", // fails as soon as the currency has an available budget
		"currencies list-exchange-rates",   // refused, see [RefusedSuite.TestUselessCommands]
		"currencies list-recurrence",       // fails as soon as there is a recurrence, in whatever currency
		"currencies list-rule",             // fails as soon as there is a rule
		"rules validate-action-expression", // refused, see [RefusedSuite.TestUselessCommands]
	}
}

// answeredCommands collects the commands that the server has answered as they expect. The suites of a run share it,
// also those that run in parallel.
type answeredCommands struct {
	mutex sync.Mutex
	names map[string]bool
}

// add notes the command of the run `ff3 args...` with the result res, if the run shows that the server answered it as
// expected. A nil receiver notes nothing.
func (a *answeredCommands) add(args []string, res dockerResult) {
	if a == nil || !answered(args, res) {
		return
	}
	a.mutex.Lock()
	defer a.mutex.Unlock()
	a.names[commandOf(args)] = true
}

// commandOf returns the `<group> <verb>` of the arguments args, which can start with global flags.
func commandOf(args []string) string {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		if args[0] != readOnlyFlag { // the only global flag without a value
			args = args[1:]
		}
		args = args[min(1, len(args)):]
	}

	return strings.Join(args[:min(2, len(args))], " ")
}

// answered reports whether the run `ff3 args...` with the result res shows that the server answered the command as
// expected: with exit code 0, or for `--batch` with at least one line that is ok. What ff3 prints without the server is
// no answer.
func answered(args []string, res dockerResult) bool {
	for _, offline := range []string{dryRun, printFields, "--help", "-h"} {
		if slices.Contains(args, offline) {
			return false
		}
	}
	if !slices.Contains(args, "--batch") {
		return res.exitCode == 0
	}
	for line := range strings.Lines(res.stdout) {
		var result batchLine
		if json.Unmarshal([]byte(line), &result) == nil && result.Result == "ok" {
			return true
		}
	}

	return false
}

// everyCommand returns the collection for a run of t, and fails t after its last suite if a command of ff3 is missing
// in it. It checks nothing if the run selects only some of the tests, or if a test has failed: a command can be missing
// for that reason.
func everyCommand(t *testing.T) *answeredCommands {
	t.Helper()

	golden := &DriftSuite{}
	golden.SetT(t)
	commands := golden.golden()
	collected := &answeredCommands{names: map[string]bool{}}
	t.Cleanup(func() {
		if t.Failed() || selective() {
			t.Log("not checked whether the server has answered every command: only some tests ran, or one failed")

			return
		}
		golden.fail(commandFindings(commands, collected.names, neverAnswered()))
	})

	return collected
}

// selective reports whether the flags of `go test` select only some of the tests of a suite or of TestContract.
func selective() bool {
	value := func(name string) string { return flag.Lookup(name).Value.String() }

	return strings.Contains(value("test.run")+value("test.skip"), "/") || value("testify.m") != ""
}

// commandFindings returns a finding for every command that is not in answered, except those in never. An entry of never
// is stale when its command is in answered or does not exist.
func commandFindings(commands []goldenCommand, answered map[string]bool, never []string) []string {
	required, excepted, stale := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, command := range commands {
		required[command.name] = true
	}
	for _, name := range never {
		excepted[name] = !required[name]
		stale[name] = answered[name]
		required[name] = false
	}

	findings := missing(required, answered, "no contract test in which the server answers as expected: ff3 ")
	findings = append(findings, missing(stale, nil, "stale entry in neverAnswered, the server answers: ff3 ")...)

	return append(findings, missing(excepted, nil, "stale entry in neverAnswered, no such command: ff3 ")...)
}

// TestCommandFindings checks commandFindings on single commands. It needs no instance.
func TestCommandFindings(t *testing.T) {
	commands := []goldenCommand{{name: "x get"}}
	for name, tc := range map[string]struct {
		answered map[string]bool
		never    []string
		want     []string
	}{
		"answered": {answered: map[string]bool{"x get": true}},
		"not answered": {
			want: []string{"no contract test in which the server answers as expected: ff3 x get"},
		},
		"not answered, with an entry": {never: []string{"x get"}},
		"answered, with an entry": {
			answered: map[string]bool{"x get": true}, never: []string{"x get"},
			want: []string{"stale entry in neverAnswered, the server answers: ff3 x get"},
		},
		"no such command, with an entry": {
			answered: map[string]bool{"x get": true}, never: []string{"y get"},
			want: []string{"stale entry in neverAnswered, no such command: ff3 y get"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, commandFindings(commands, tc.answered, tc.never))
		})
	}
}

// TestAnswered checks which runs count as an answer of the server, and for which command. It needs no instance.
func TestAnswered(t *testing.T) {
	const okLine = `{"result":"ok"}` + "\n"
	for name, tc := range map[string]struct {
		args []string
		res  dockerResult
		want map[string]bool
	}{
		"exit code 0": {args: []string{"x", "get", "1"}, want: map[string]bool{"x get": true}},
		"global flags": {
			args: []string{readOnlyFlag, "--log-level", "debug", "x", "get"}, want: map[string]bool{"x get": true},
		},
		"a failure":  {args: []string{"x", "get", "1"}, res: dockerResult{exitCode: 1}},
		"a preview":  {args: []string{"x", "store", dryRun}},
		"the fields": {args: []string{"x", "store", printFields}},
		"the help":   {args: []string{"x", "get", "--help"}},
		"a batch with an ok line and a failed one": {
			args: []string{"x", "get", "--batch"},
			res:  dockerResult{exitCode: 1, stdout: `{"result":"failed"}` + "\n" + okLine},
			want: map[string]bool{"x get": true},
		},
		"a batch without an ok line": {
			args: []string{"x", "get", "--batch"}, res: dockerResult{exitCode: 1, stdout: `{"result":"failed"}` + "\n"},
		},
		"an empty batch": {args: []string{"x", "get", "--batch"}},
	} {
		t.Run(name, func(t *testing.T) {
			collected := &answeredCommands{names: map[string]bool{}}

			collected.add(tc.args, tc.res)

			if tc.want == nil {
				tc.want = map[string]bool{}
			}
			assert.Equal(t, tc.want, collected.names)
		})
	}
}
