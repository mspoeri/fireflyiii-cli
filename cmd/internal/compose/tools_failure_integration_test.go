//go:build integration

package compose_test

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
)

type reply struct {
	status int
	body   string
}

// ToolsFailureSuite holds what must not change when code moves between the layers: it asserts only requests, output and
// texts.
type ToolsFailureSuite struct {
	suite.Suite

	server *httptest.Server
	// replies holds the answers by method and path.
	replies map[string]reply
	got     []string
	bodies  []string
}

func onePageOf(entries ...string) string {
	return fmt.Sprintf(`{"data":[%s],"meta":{"pagination":{"total":%d,"count":%[2]d,"per_page":50,"current_page":1,`+
		`"total_pages":1}}}`, strings.Join(entries, ","), len(entries))
}

// fullSplit returns a split with the given tags, category and note, which are JSON.
func fullSplit(journal, tags, category, notes string) string {
	return fmt.Sprintf(`{"transaction_journal_id":%q,"description":"d","date":"2026-07-03T00:00:00+02:00",`+
		`"amount":"1.00","type":"withdrawal","source_id":"5","destination_id":"6","tags":%s,"category_name":%s,"notes":%s}`,
		journal, tags, category, notes)
}

func (s *ToolsFailureSuite) SetupSubTest() {
	s.got, s.bodies = nil, nil
	transaction := func(id, journal string) reply {
		return reply{http.StatusOK, fmt.Sprintf(`{"data":{"id":%q,"attributes":{"transactions":[`+
			`{"transaction_journal_id":%q,"description":"d"}]}}}`, id, journal)}
	}
	s.replies = map[string]reply{
		"GET /api/v1/transactions/12": transaction("12", "14"),
		"GET /api/v1/transactions/7":  transaction("7", "8"),
		"GET /api/v1/link-types": {http.StatusOK, onePageOf(
			`{"id":"4","attributes":{"name":"Refund","inward":"is refunded by","outward":"refunds"}}`)},
		"GET /api/v1/transaction-journals/14/links": {http.StatusOK, onePageOf()},
		postLink: {http.StatusOK, `{"data":{"id":"31"}}`},
	}
	s.addHits()
	t := s.T()
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		s.got = append(s.got, key)
		if r.Method != http.MethodGet {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("body: %v", err)
			}
			s.bodies = append(s.bodies, string(body))
		}
		answer, ok := s.replies[key]
		if !ok {
			t.Errorf("no reply for %s", key)
			answer.status = http.StatusTeapot
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer.status)
		fmt.Fprint(w, answer.body)
	}))
}

// otherSplits are the splits of transaction 1 that the search does not find.
func otherSplits() string {
	return fullSplit("12", `["a"]`, `null`, `null`) + "," + fullSplit("13", `[]`, `null`, `null`)
}

// addHits adds the replies for a search that finds the split 11 of transaction 1, which also has 12 and 13, and the
// split 21, the only one of transaction 2.
func (s *ToolsFailureSuite) addHits() {
	first := fullSplit("11", `["a"]`, `null`, `"n"`)
	second := fullSplit("21", `["a"]`, `null`, `null`)
	for key, body := range map[string]string{
		"GET /api/v1/tags":                onePageOf(),
		"GET /api/v1/categories":          onePageOf(),
		"GET /api/v1/search/transactions": onePageOf(editGroup("1", `"t"`, first), editGroup("2", `null`, second)),
		getFirst:                          editAnswer("1", `"t"`, first, otherSplits()),
		getSecond:                         editAnswer("2", `null`, second),
	} {
		s.replies[key] = reply{http.StatusOK, body}
	}
	s.addStored(`["a"]`, `"Food"`, `"n"`, `null`)
}

// addStored adds the answers to the updates: the splits 11 and 21 with these tags and this category, and with a note
// each.
func (s *ToolsFailureSuite) addStored(tags, category, firstNote, secondNote string) {
	first, second := fullSplit("11", tags, category, firstNote), fullSplit("21", tags, category, secondNote)
	s.replies[putFirst] = reply{http.StatusOK, editAnswer("1", `"t"`, first, otherSplits())}
	s.replies[putSecond] = reply{http.StatusOK, editAnswer("2", `null`, second)}
}

func (s *ToolsFailureSuite) TearDownSubTest() { s.server.Close() }

// run returns the output and the text of the error, which is empty without one.
func (s *ToolsFailureSuite) run(args ...string) (string, string) {
	s.T().Helper()
	var stdout bytes.Buffer
	err := compose.RunCLI(s.T().Context(), &compose.CLIProcess{
		Args:      append([]string{"--url", s.server.URL, "--token", "t0k3n", "tools"}, args...),
		LookupEnv: func(string) (string, bool) { return "", false },
		Stdin:     strings.NewReader(""), Stdout: &stdout, Stderr: io.Discard,
	})
	if err == nil {
		return stdout.String(), ""
	}

	return stdout.String(), err.Error()
}

func (s *ToolsFailureSuite) TestLink() {
	const maybe = "the link may have been created, running the command again is safe: "
	for want, answer := range map[string]reply{
		"firefly api: " + maybe + "server error: boom": {http.StatusInternalServerError, `{"message":"boom"}`},
		maybe + "unusable answer: no link ID":          {http.StatusOK, `{"data":{}}`},
		maybe + "unusable answer: no JSON object":      {http.StatusOK, `x`},
	} {
		s.Run(want, func() {
			s.replies[postLink] = answer

			out, text := s.run("link-transactions", "12", "7", "--type", "refund")

			s.Equal(want, text)
			s.Empty(out)
			s.Equal(postLink, s.got[len(s.got)-1])
		})
	}
}

func (s *ToolsFailureSuite) TestEdit() {
	const (
		notAll  = "not every transaction was changed as planned, see the output"
		stopped = "stopped (transactions left: 1), changes may have been made, see the output: transaction 1: "
	)
	args := []string{"edit-transactions", "--query", "q", "--category", "Food"}
	for _, tc := range []struct {
		reply              reply
		result, kind, text string
		goesOn             bool
	}{
		{reply{http.StatusUnprocessableEntity, `{"message":"no"}`}, "failed", "rejected", notAll, true},
		{reply{http.StatusNotFound, `{}`}, "failed", "not-found", notAll, true},
		{
			reply{http.StatusInternalServerError, `{"message":"boom"}`},
			"unknown", "server",
			"firefly api: " + stopped + "server error: boom", false,
		},
		{
			reply{http.StatusOK, `{}`},
			"unknown", "unexpected",
			stopped + "unusable answer: not a complete transaction", false,
		},
	} {
		s.Run(fmt.Sprint("the PUT answers ", tc.reply), func() {
			s.replies[putFirst] = tc.reply

			out, text := s.run(args...)

			s.Equal(tc.text, text)
			s.Contains(out, `"kind":"`+tc.kind+`","result":"`+tc.result+`"`)
			if tc.goesOn {
				s.Contains(s.got, putSecond)
			} else {
				s.Equal(putFirst, s.got[len(s.got)-1])
			}
		})
	}

	s.Run("the last tag, and all splits in the body", func() {
		s.addStored(`[]`, `null`, `"n"`, `null`)

		_, text := s.run("edit-transactions", "--query", "q", "--remove-tag", "a")

		s.Empty(text)
		s.JSONEq(`{"apply_rules":false,"group_title":"t","transactions":[{"transaction_journal_id":"11","tags":[]},`+
			`{"transaction_journal_id":"12"},{"transaction_journal_id":"13"}]}`, s.bodies[0])
	})

	s.Run("a category and a note, without tags", func() {
		s.addStored(`["a"]`, `"Food"`, `"n\n\nm"`, `"m"`)

		_, text := s.run(append(args, "--append-note", "m")...)

		s.Empty(text)
		s.JSONEq(`{"apply_rules":false,"group_title":"t","transactions":[{"transaction_journal_id":"11",`+
			`"category_name":"Food","notes":"n\n\nm"},{"transaction_journal_id":"12"},{"transaction_journal_id":"13"}]}`,
			s.bodies[0])
	})
}

// TestReadOnlyService calls the service itself, because the handler refuses first.
func (s *ToolsFailureSuite) TestReadOnlyService() {
	service := func() *domain.Firefly {
		cfg := config.Firefly{URL: s.server.URL, Token: "t", ReadOnly: true}

		return compose.FireflyDomain(compose.FireflyAdapter(slog.New(slog.DiscardHandler), cfg), cfg)
	}

	s.Run("link", func() {
		_, err := service().LinkTransactions(s.T().Context(), domain.LinkRequest{From: "12", To: "7", Type: "Refund"})

		s.Require().ErrorIs(err, domain.ErrReadOnly)
		s.Empty(s.bodies)
	})

	s.Run("edit", func() {
		err := service().EditTransactions(s.T().Context(), &domain.EditRequest{Query: "q", RemoveTags: []string{"a"}},
			func(*domain.SplitEdit) error { return nil })

		s.Require().ErrorIs(err, domain.ErrReadOnly)
		s.Empty(s.bodies)
	})
}

func TestToolsFailure(t *testing.T) {
	suite.Run(t, new(ToolsFailureSuite))
}
