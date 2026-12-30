//go:build integration

package compose_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const (
	getFirst     = "GET /api/v1/transactions/1"
	getSecond    = "GET /api/v1/transactions/2"
	putFirst     = "PUT /api/v1/transactions/1"
	putSecond    = "PUT /api/v1/transactions/2"
	searchSecond = "GET /api/v1/search/transactions?page=2"
)

var errClosed = errors.New("closed")

// closedOutput is a standard output that takes one line and is closed then.
type closedOutput struct{ lines int }

func (c *closedOutput) Write(p []byte) (int, error) {
	if c.lines > 0 {
		return 0, errClosed
	}
	c.lines++

	return len(p), nil
}

// ToolsEditWireSuite runs `tools edit-transactions` against a local server with two pages of hits: the split 12 of
// transaction 1, which also has 11, and the only split 21 of transaction 2.
type ToolsEditWireSuite struct {
	suite.Suite

	server *httptest.Server
	// answers holds the answers by method and path, with ?page=2 for a second page. A request without one gets none: the
	// server closes the connection.
	answers map[string]string
	got     []string
	bodies  []string
	// stderr has the log of the last run.
	stderr bytes.Buffer
}

func TestToolsEditWire(t *testing.T) {
	suite.Run(t, new(ToolsEditWireSuite))
}

func editSplit(journal, category string) string {
	return `{"transaction_journal_id":"` + journal + `","description":"text ` + journal +
		`","date":"2026-07-03T00:00:00+02:00","amount":"1.00","type":"withdrawal","source_id":"5","destination_id":"6",` +
		`"tags":["a"],"category_name":` + category + `,"notes":null}`
}

func editGroup(id, title string, splits ...string) string {
	return fmt.Sprintf(`{"type":"transactions","id":%q,"attributes":{"group_title":%s,"transactions":[%s]}}`, id, title,
		strings.Join(splits, ","))
}

func editAnswer(id, title string, splits ...string) string {
	return `{"data":` + editGroup(id, title, splits...) + `}`
}

func (s *ToolsEditWireSuite) SetupSubTest() {
	s.got, s.bodies = nil, nil
	s.answers = map[string]string{
		"GET /api/v1/categories": `{"data":[],"meta":{"pagination":{"total":0,"count":0,"per_page":50,"current_page":1,` +
			`"total_pages":1}}}`,
		getFirst:  editAnswer("1", `"title"`, editSplit("11", "null"), editSplit("12", "null")),
		getSecond: editAnswer("2", "null", editSplit("21", "null")),
		putFirst:  editAnswer("1", `"title"`, editSplit("11", "null"), editSplit("12", `"Food"`)),
		putSecond: editAnswer("2", "null", editSplit("21", `"Food"`)),
	}
	maps.Copy(s.answers, linkPages("/api/v1/search/transactions",
		editGroup("1", `"title"`, editSplit("12", "null")), editGroup("2", "null", editSplit("21", "null"))))

	t := s.T()
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The program waits for the answer, so nothing else touches the suite now.
		key := r.Method + " " + r.URL.Path
		if r.URL.Query().Get("page") == "2" {
			key += "?page=2"
		}
		s.got = append(s.got, key)
		if r.Method != http.MethodGet {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("body: %v", err)
			}
			s.bodies = append(s.bodies, string(body))
		}
		answer, ok := s.answers[key]
		if !ok {
			panic(http.ErrAbortHandler) // closes the connection
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, answer)
	}))
}

func (s *ToolsEditWireSuite) TearDownSubTest() { s.server.Close() }

func (s *ToolsEditWireSuite) runTo(stdout io.Writer, args ...string) error {
	s.T().Helper()
	s.stderr.Reset()

	return compose.RunCLI(s.T().Context(), &compose.CLIProcess{
		Args:      append([]string{"--url", s.server.URL, "--token", "t0k3n"}, args...),
		LookupEnv: func(string) (string, bool) { return "", false },
		ReadFile:  os.ReadFile,
		Stdin:     strings.NewReader(""),
		Stdout:    stdout,
		Stderr:    &s.stderr,
	})
}

func (s *ToolsEditWireSuite) run(args ...string) (string, error) {
	s.T().Helper()
	var stdout bytes.Buffer
	err := s.runTo(&stdout, args...)

	return stdout.String(), err
}

// setFood returns the command that sets the category of all hits.
func setFood() []string {
	return []string{"tools", "edit-transactions", "--query", "text", "--category", "Food"}
}

func editLists() []string {
	return []string{"GET /api/v1/categories", "GET /api/v1/search/transactions", searchSecond}
}

func editLine(result, id, journal string) string {
	return `{"amount":"1.00","changes":{"category":{"new":"Food","old":null}},"command":"tools edit-transactions",` +
		`"date":"2026-07-03T00:00:00+02:00","description":"text ` +
		journal + `","id":"` + id + `","journal_id":"` + journal + `","result":"` + result + `"}` + "\n"
}

func (s *ToolsEditWireSuite) TestRequests() {
	s.Run("a PUT has all splits, and only the fields that change", func() {
		stdout, err := s.run(setFood()...)

		s.Require().NoError(err)
		s.Equal(editLine("ok", "1", "12")+editLine("ok", "2", "21"), stdout)
		s.Equal(append(editLists(), getFirst, putFirst, getSecond, putSecond), s.got)
		s.Require().Len(s.bodies, 2)
		s.JSONEq(`{"apply_rules":false,"group_title":"title","transactions":[{"transaction_journal_id":"11"},`+
			`{"transaction_journal_id":"12","category_name":"Food"}]}`, s.bodies[0])
		s.JSONEq(`{"apply_rules":false,"transactions":[{"transaction_journal_id":"21","category_name":"Food"}]}`,
			s.bodies[1])
	})

	s.Run("the ID of a split is sent as it was read", func() {
		s.answers[getFirst] = editAnswer("1", `"title"`, editSplit("0011", "null"), editSplit("12", "null"))
		s.answers[putFirst] = editAnswer("1", `"title"`, editSplit("0011", "null"), editSplit("12", `"Food"`))

		_, err := s.run(setFood()...)

		s.Require().NoError(err)
		s.Contains(s.bodies[0], `{"transaction_journal_id":"0011"}`)
	})

	s.Run("text that looks like a flag is meant after an equals sign", func() {
		stdout, err := s.run(append(setFood()[:2:2], "--query=pay --yes now", "--category", "Food", "--dry-run")...)

		s.Require().NoError(err)
		s.Equal(editLine("planned", "1", "12")+editLine("planned", "2", "21"), stdout)
	})

	s.Run("a dry run sends only GET requests, also with --read-only", func() {
		for _, global := range [][]string{nil, {"--read-only"}} {
			s.got = nil

			stdout, err := s.run(slices.Concat(global, setFood(), []string{"--dry-run"})...)

			s.Require().NoError(err)
			s.Equal(editLine("planned", "1", "12")+editLine("planned", "2", "21"), stdout)
			s.Equal(append(editLists(), getFirst, getSecond), s.got)
		}
	})
}

func (s *ToolsEditWireSuite) TestStops() {
	s.Run("a list that cannot be read completely stops the run before the first change", func() {
		page, first := s.answers[searchSecond], s.answers["GET /api/v1/categories"]
		for key, broken := range map[string]string{
			searchSecond:             strings.Replace(page, `"total":2`, `"total":3`, 1),
			"GET /api/v1/categories": `{"data":[]}`,
		} {
			s.answers[searchSecond], s.answers["GET /api/v1/categories"] = page, first
			s.answers[key] = broken
			s.got = nil

			stdout, err := s.run(setFood()...)

			s.Require().Error(err)
			s.Require().NotErrorIs(err, domain.ErrEditStopped)
			s.Empty(stdout)
			s.NotContains(s.got, getFirst)
		}
	})

	s.Run("an ID that would not reach the same split is not sent", func() {
		for _, id := range []string{"", "0", "12 x", "-12", "9223372036854775808"} {
			for _, dryRun := range []string{"--dry-run", "--dry-run=false"} {
				s.answers[getFirst] = editAnswer("1", `"title"`, editSplit(id, "null"), editSplit("12", "null"))
				s.got = nil

				stdout, err := s.run(append(setFood(), dryRun)...)

				s.Require().ErrorIs(err, domain.ErrEditStopped, id)
				s.Contains(stdout, `"kind":"unexpected","result":"failed"`, id)
				s.Equal(append(editLists(), getFirst), s.got, id)
			}
		}
	})

	s.Run("a transaction that changed since the search is not touched, and the others are", func() {
		s.answers[getFirst] = editAnswer("1", "null", editSplit("11", "null"))

		stdout, err := s.run(setFood()...)

		s.Require().ErrorIs(err, domain.ErrEditFailed)
		s.Contains(stdout, `"error":"not changed: the transaction no longer has this split: 12"`)
		s.Contains(stdout, `"kind":"not-changed","result":"failed"`)
		s.True(strings.HasSuffix(stdout, editLine("ok", "2", "21")), stdout)
		s.Equal(append(editLists(), getFirst, getSecond, putSecond), s.got)
	})

	s.Run("a transaction whose splits have different accounts is not touched, also in a dry run", func() {
		s.answers[getFirst] = editAnswer("1", `"title"`,
			strings.Replace(editSplit("11", "null"), `"source_id":"5"`, `"source_id":"7"`, 1), editSplit("12", "null"))
		for flag, reads := range map[string][]string{"--dry-run": {getSecond}, "": {getSecond, putSecond}} {
			s.got = nil

			stdout, err := s.run(strings.Fields(strings.Join(append(setFood(), flag), " "))...)

			s.Require().ErrorIs(err, domain.ErrEditFailed)
			s.Contains(stdout, `the splits of the transaction have different accounts`)
			s.Contains(stdout, `"kind":"not-changed","result":"failed"`)
			s.Equal(2, strings.Count(stdout, "\n"))
			s.Equal(slices.Concat(editLists(), []string{getFirst}, reads), s.got)
		}
	})

	s.Run("a lost answer is unknown, and nothing else is sent", func() {
		delete(s.answers, putFirst)

		stdout, err := s.run(setFood()...)

		s.Require().ErrorIs(err, domain.ErrEditStopped)
		s.Equal(1, strings.Count(stdout, "\n"))
		s.Contains(stdout, `"kind":"transport","result":"unknown"`)
		s.server.Close() // waits for the handler, which the broken connection does not
		s.Equal(append(editLists(), getFirst, putFirst), s.got)
	})

	s.Run("an answer that differs from the plan is shown, and nothing else is sent", func() {
		s.answers[putFirst] = editAnswer("1", `"title"`, editSplit("11", "null"), editSplit("12", `"Fööd"`))

		stdout, err := s.run(setFood()...)

		s.Require().ErrorIs(err, domain.ErrStoredOtherwise)
		s.Contains(stdout, `stored something else: category \"Fööd\"`)
		s.Contains(stdout, `"kind":"stored-otherwise","result":"failed"`)
		s.Equal(append(editLists(), getFirst, putFirst), s.got)
	})

	s.Run("moved money is shown, and nothing else is sent", func() {
		moved := strings.NewReplacer(`"source_id":"5"`, `"source_id":"7"`, `"destination_id":"6"`, `"destination_id":"8"`)
		s.answers[putFirst] = moved.Replace(editAnswer("1", `"title"`, editSplit("11", "null"), editSplit("12", `"Food"`)))

		stdout, err := s.run(setFood()...)

		s.Require().ErrorIs(err, domain.ErrOtherValues)
		s.Contains(stdout, `split 11: source account \"7\", split 11: destination account \"8\", source account \"7\"`)
		s.Contains(stdout, `"kind":"stored-otherwise","result":"failed"`)
		s.Equal(append(editLists(), getFirst, putFirst), s.got)
	})

	s.Run("an answer without an account is unknown after the update", func() {
		for _, id := range []string{`"source_id":""`, `"x":"5"`} {
			s.got = nil
			s.answers[putFirst] = strings.Replace(
				editAnswer("1", `"title"`, editSplit("11", "null"), editSplit("12", `"Food"`)), `"source_id":"5"`, id, 1)

			stdout, err := s.run(setFood()...)

			s.Require().ErrorIs(err, port.ErrAnswer)
			s.Contains(stdout, `"kind":"unexpected","result":"unknown"`)
			s.Equal(append(editLists(), getFirst, putFirst), s.got)
		}
	})

	s.Run("nothing else is sent after stdout is closed", func() {
		s.answers["GET /api/v1/search/transactions"] = strings.Replace(s.answers["GET /api/v1/search/transactions"],
			editSplit("12", "null"), editSplit("11", "null")+","+editSplit("12", "null"), 1)
		s.answers[putFirst] = editAnswer("1", `"title"`, editSplit("11", `"Food"`), editSplit("12", `"Food"`))

		err := s.runTo(&closedOutput{}, setFood()...)

		s.Require().ErrorIs(err, errClosed)
		s.Require().ErrorContains(err, "stopped (transactions left: 1), changes may have been made")
		s.Equal(append(editLists(), getFirst, putFirst), s.got)
	})
}

// TestExpect covers `--expect`, the number of splits that the search must find.
func (s *ToolsEditWireSuite) TestExpect() {
	s.Run("the number of splits on all pages changes them as without the flag", func() {
		stdout, err := s.run(append(setFood(), "--expect", "2")...)

		s.Require().NoError(err)
		s.Equal(editLine("ok", "1", "12")+editLine("ok", "2", "21"), stdout)
		s.Equal(append(editLists(), getFirst, putFirst, getSecond, putSecond), s.got)
	})

	s.Run("another number changes nothing and reads no transaction, also in a dry run", func() {
		for _, expected := range []string{"0", "1", "3"} {
			for _, dryRun := range []string{"--dry-run", "--dry-run=false"} {
				s.got = nil

				stdout, err := s.run(append(setFood(), "--expect", expected, dryRun)...)

				s.requireOtherNumber(err, "2", expected)
				s.Empty(stdout)
				s.Equal(editLists(), s.got)
			}
		}
	})

	s.Run("splits are counted, not transactions", func() {
		s.answers["GET /api/v1/search/transactions"] = strings.Replace(s.answers["GET /api/v1/search/transactions"],
			editSplit("12", "null"), editSplit("11", "null")+","+editSplit("12", "null"), 1)
		s.answers[putFirst] = editAnswer("1", `"title"`, editSplit("11", `"Food"`), editSplit("12", `"Food"`))

		_, err := s.run(append(setFood(), "--expect", "2")...)

		s.requireOtherNumber(err, "3", "2")
		s.Equal(editLists(), s.got)

		stdout, err := s.run(append(setFood(), "--expect", "3")...)

		s.Require().NoError(err)
		s.Equal(editLine("ok", "1", "11")+editLine("ok", "1", "12")+editLine("ok", "2", "21"), stdout)
	})

	s.Run("0 is right for a search that finds nothing", func() {
		s.findNothing()

		stdout, err := s.run(append(setFood(), "--expect", "0")...)

		s.Require().NoError(err)
		s.Empty(stdout)

		_, err = s.run(append(setFood(), "--expect", "1")...)

		s.requireOtherNumber(err, "0", "1")
	})
}

// requireOtherNumber requires the error for a search that found another number of splits than expected.
func (s *ToolsEditWireSuite) requireOtherNumber(err error, found, expected string) {
	s.T().Helper()

	s.Require().ErrorContains(err, "found "+found+", expected "+expected)
	s.Require().Equal(1, exitcode.Of(err))
}

// findNothing makes the search answer with an empty list.
func (s *ToolsEditWireSuite) findNothing() {
	s.answers["GET /api/v1/search/transactions"] = s.answers["GET /api/v1/categories"]
}

// TestFoundCount covers the log line of a dry run, whose number is meant for `--expect`.
func (s *ToolsEditWireSuite) TestFoundCount() {
	const found = `^time=\S+ level=INFO msg="splits found" count=%d\n$`

	s.Run("a dry run logs the number of splits that the search found", func() {
		stdout, err := s.run(append(setFood(), "--dry-run")...)

		s.Require().NoError(err)
		s.Equal(editLine("planned", "1", "12")+editLine("planned", "2", "21"), stdout)
		s.Regexp(fmt.Sprintf(found, 2), s.stderr.String())
	})

	s.Run("a split that has the wanted values counts, although it gets no line", func() {
		s.answers[getFirst] = editAnswer("1", `"title"`, editSplit("11", "null"), editSplit("12", `"Food"`))

		stdout, err := s.run(append(setFood(), "--dry-run")...)

		s.Require().NoError(err)
		s.Equal(editLine("planned", "2", "21"), stdout)
		s.Regexp(fmt.Sprintf(found, 2), s.stderr.String())

		stdout, err = s.run(append(setFood(), "--expect", "2")...)

		s.Require().NoError(err)
		s.Equal(editLine("ok", "2", "21"), stdout)
	})

	s.Run("a dry run logs 0 for a search that finds nothing", func() {
		s.findNothing()

		stdout, err := s.run(append(setFood(), "--dry-run")...)

		s.Require().NoError(err)
		s.Empty(stdout)
		s.Regexp(fmt.Sprintf(found, 0), s.stderr.String())
	})

	s.Run("a real run logs nothing", func() {
		_, err := s.run(setFood()...)

		s.Require().NoError(err)
		s.Empty(s.stderr.String())
	})
}

// TestNothingIsSent covers the runs that must not even read.
func (s *ToolsEditWireSuite) TestNothingIsSent() {
	command := []string{"tools", "edit-transactions"}
	query := append(slices.Clone(command), "--query", "text")
	for name, tc := range map[string]struct {
		args []string
		text string
	}{
		"--read-only":        {append([]string{"--read-only"}, setFood()...), "not allowed with --read-only"},
		"no query":           {append(slices.Clone(command), "--category", "Food"), "missing flag --query"},
		"no change":          {query, "no change given"},
		"--query twice":      {append(setFood(), "--query", "x"), "--query given more than once"},
		"an argument":        {append(setFood(), "1"), `unexpected argument "1"`},
		"an empty category":  {append(slices.Clone(query), "--category", ""), "--category: empty value"},
		"broken query":       {append(setFood()[:2:2], "--query", "\xff", "--category", "x"), "--query: invalid UTF-8"},
		"broken tag":         {append(slices.Clone(query), "--add-tag", "a\xff"), "--add-tag: invalid UTF-8"},
		"broken old tag":     {append(slices.Clone(query), "--remove-tag", "a\xff"), "--remove-tag: invalid UTF-8"},
		"broken category":    {append(slices.Clone(query), "--category", "a\xff"), "--category: invalid UTF-8"},
		"broken note":        {append(slices.Clone(query), "--append-note", "a\xff"), "--append-note: invalid UTF-8"},
		"tags in other case": {append(slices.Clone(query), "--add-tag", "a", "--add-tag", "A"), "differ only in case"},
		"a long tag": {
			append(slices.Clone(query), "--add-tag", strings.Repeat("a", 256)), "--add-tag: longer than 255 characters",
		},
		"a flag in the query": {
			append(slices.Clone(command), "--query", "pay --yes now", "--category", "x"),
			"the flag --yes is part of the value of --query; give it separately, or write --query=<value>",
		},
		"a flag in the note": {
			append(slices.Clone(query), "--append-note", "see --dry-run"),
			"the flag --dry-run is part of the value of --append-note",
		},
		"a flag for the note": {
			append(slices.Clone(query), "--append-note", "--dry-run"), "flag needs an argument: -append-note",
		},
		"--expect in the query": {
			append(slices.Clone(command), "--query", "text --expect 5", "--category", "x"),
			"the flag --expect is part of the value of --query",
		},
		"--expect in the note": {
			append(slices.Clone(query), "--append-note", "checked --expect 5"),
			"the flag --expect is part of the value of --append-note",
		},
		"--expect in the category": {
			append(slices.Clone(query), "--category", "Food --expect 5"),
			"the flag --expect is part of the value of --category",
		},
		"--expect as the category": {
			append(slices.Clone(query), "--category", "--expect=5"),
			"the flag --expect is part of the value of --category",
		},
		"--batch":           {append(slices.Clone(command), "--batch"), "--batch not supported"},
		"a negative number": {append(setFood(), "--expect", "-1"), "--expect: "},
		"a fraction":        {append(setFood(), "--expect", "1.5"), "--expect: "},
		"a word as number":  {append(setFood(), "--expect", "two"), "--expect: "},
		"an empty number":   {append(setFood(), "--expect", ""), "--expect: "},
	} {
		s.Run(name, func() {
			stdout, err := s.run(tc.args...)

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().ErrorContains(err, tc.text)
			s.Empty(stdout)
			s.Empty(s.got)
		})
	}

	s.Run("a query that Firefly III does not apply as it is written", func() {
		for query, text := range map[string]string{
			"descr_contains:x":        `does not know the operator "descr_contains"`,
			"tag_is: type:withdrawal": `the operator "tag_is" has no value`,
			`from:""`:                 `the operator "from" has an empty value`,
			"-sepa_ct_is:x":           `Firefly III fails on the operator "sepa_ct_is" if a dash negates it`,
		} {
			_, err := s.run(append(slices.Clone(command), "--query", query, "--category", "Food")...)

			var refused *port.QueryError
			s.Require().ErrorAs(err, &refused)
			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().ErrorContains(err, text)
		}
		s.Empty(s.got)
	})
}
