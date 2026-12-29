//go:build integration

package compose_test

import (
	"bytes"
	"context"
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
	"github.com/mspoeri/fireflyiii-cli/internal/apperror"
	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

const postLink = "POST /api/v1/transaction-links"

// noTransactionID is the rule of the adapter for every ID in a path.
const noTransactionID = "an ID is a number from 1 to 2147483646, written in digits only"

// ToolsWireSuite runs the commands of the group tools against a local server and checks the requests that arrive.
type ToolsWireSuite struct {
	suite.Suite

	server *httptest.Server
	// answers holds the answers by method and path, with ?page=2 for a second page. A POST without one gets none: the
	// server closes the connection.
	answers map[string]string
	got     []string
	body    string
}

// linkPages returns the two pages of a list with one entry each, by the key of the request.
func linkPages(path, first, second string) map[string]string {
	page := func(number int, entry string) string {
		return fmt.Sprintf(`{"data":[%s],"meta":{"pagination":{"total":2,"count":1,"per_page":1,"current_page":%d,`+
			`"total_pages":2}}}`, entry, number)
	}

	return map[string]string{"GET " + path: page(1, first), "GET " + path + "?page=2": page(2, second)}
}

func linkBetween(id, inward, outward string) string {
	return `{"type":"transaction_links","id":"` + id + `","attributes":{"link_type_id":"4","inward_id":"` + inward +
		`","outward_id":"` + outward + `"}}`
}

func (s *ToolsWireSuite) SetupSubTest() {
	s.got, s.body = nil, ""
	s.answers = map[string]string{postLink: `{"data":{"id":"31"}}`}
	for id, journal := range map[string]string{"12": "14", "7": "8"} {
		s.answers["GET /api/v1/transactions/"+id] = `{"data":{"id":"` + id + `","attributes":{"transactions":[` +
			`{"transaction_journal_id":"` + journal + `","description":"text"}]}}}`
	}
	s.addPages("/api/v1/link-types",
		`{"type":"link_types","id":"1","attributes":{"name":"Paid","inward":"is paid by","outward":"pays"}}`,
		`{"type":"link_types","id":"4","attributes":{"name":"Refund","inward":"is refunded by","outward":"refunds"}}`)
	s.addPages("/api/v1/transaction-journals/14/links", linkBetween("20", "14", "99"), linkBetween("21", "99", "14"))

	t := s.T()
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The program waits for the answer, so nothing else touches the suite now.
		key := r.Method + " " + r.URL.Path
		if r.URL.Query().Get("page") == "2" {
			key += "?page=2"
		}
		s.got = append(s.got, key)
		if r.Method == http.MethodPost {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("body: %v", err)
			}
			s.body = string(body)
		}
		answer, ok := s.answers[key]
		if !ok {
			panic(http.ErrAbortHandler) // closes the connection
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, answer)
	}))
}

func (s *ToolsWireSuite) TearDownSubTest() { s.server.Close() }

func (s *ToolsWireSuite) addPages(path, first, second string) {
	maps.Copy(s.answers, linkPages(path, first, second))
}

func (s *ToolsWireSuite) run(ctx context.Context, args ...string) (string, error) {
	s.T().Helper()
	var stdout, stderr bytes.Buffer
	err := compose.RunCLI(ctx, &compose.CLIProcess{
		Args:      append([]string{"--url", s.server.URL, "--token", "t0k3n"}, args...),
		LookupEnv: func(string) (string, bool) { return "", false },
		ReadFile:  os.ReadFile,
		Stdin:     strings.NewReader(""),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})

	return stdout.String(), err
}

// linkReads returns the requests that every run sends before it decides.
func linkReads() []string {
	return []string{
		"GET /api/v1/transactions/12", "GET /api/v1/transactions/7", "GET /api/v1/link-types",
		"GET /api/v1/link-types?page=2", "GET /api/v1/transaction-journals/14/links",
		"GET /api/v1/transaction-journals/14/links?page=2",
	}
}

func (s *ToolsWireSuite) TestLinkTransactions() {
	command := []string{"tools", "link-transactions", "--type", "refund"}

	s.Run("creates the link once, with a type of the second page", func() {
		stdout, err := s.run(s.T().Context(), slices.Concat(command, []string{"12", "7"})...)

		s.Require().NoError(err)
		s.Contains(stdout, `"link_id":"31","result":"ok","text":"12 refunds 7"`)
		s.Equal(append(linkReads(), postLink), s.got)
		s.JSONEq(`{"link_type_id":"4","inward_id":"14","outward_id":"8"}`, s.body)
	})

	s.Run("finds the link on the second page of the journal", func() {
		s.addPages("/api/v1/transaction-journals/14/links", linkBetween("20", "14", "99"), linkBetween("21", "14", "8"))

		stdout, err := s.run(s.T().Context(), slices.Concat(command, []string{"12", "7"})...)

		s.Require().NoError(err)
		s.Contains(stdout, `"link_id":"21","result":"unchanged"`)
		s.Equal(linkReads(), s.got)
	})

	s.Run("a dry run sends the same GET requests and nothing else, also with --read-only", func() {
		for _, global := range [][]string{nil, {"--read-only"}} {
			s.got = nil

			stdout, err := s.run(s.T().Context(), slices.Concat(global, command, []string{"--dry-run", "12", "7"})...)

			s.Require().NoError(err)
			s.Contains(stdout, `"result":"planned"`)
			s.Equal(linkReads(), s.got)
		}
	})

	s.Run("flags work behind the IDs too", func() {
		stdout, err := s.run(s.T().Context(), "tools", "link-transactions", "12", "7", "--type", "Refund", "--dry-run")

		s.Require().NoError(err)
		s.Contains(stdout, `"result":"planned"`)
		s.Equal(linkReads(), s.got)
	})

	s.Run("a page that cannot be read stops the run before the creation", func() {
		for _, key := range []string{linkReads()[3], linkReads()[5]} {
			answer := s.answers[key]
			s.answers[key] = "{}"

			_, err := s.run(s.T().Context(), slices.Concat(command, []string{"12", "7"})...)

			s.Require().ErrorIs(err, port.ErrNoList)
			s.NotContains(s.got, postLink)
			s.answers[key] = answer
		}
	})

	s.Run("a connection that breaks during the creation leaves it open whether the link exists", func() {
		delete(s.answers, postLink)

		stdout, err := s.run(s.T().Context(), slices.Concat(command, []string{"12", "7"})...)

		s.Require().ErrorIs(err, domain.ErrMaybeLinked)
		s.Require().ErrorContains(err, "the link may have been created, running the command again is safe")
		s.Empty(stdout)
		s.server.Close() // waits for the handler, which the broken connection does not
		s.Equal(append(linkReads(), postLink), s.got)
	})
}

// TestNothingIsSent covers the runs that must not even read.
func (s *ToolsWireSuite) TestNothingIsSent() {
	for name, tc := range map[string]struct {
		args []string
		text string
	}{
		"--read-only": {
			[]string{"--read-only", "tools", "link-transactions", "--type", "Refund", "12", "7"},
			"not allowed with --read-only",
		},
		"no type":       {[]string{"tools", "link-transactions", "12", "7"}, "missing flag --type"},
		"an empty type": {[]string{"tools", "link-transactions", "--type", "", "12", "7"}, "--type: empty value"},
		"one ID":        {[]string{"tools", "link-transactions", "--type", "Refund", "12"}, "missing argument <to-id>"},
		"the same ID":   {[]string{"tools", "link-transactions", "--type", "Refund", "7", "007"}, "<to-id>: 7 given twice"},
		"an ID of text": {
			[]string{"tools", "link-transactions", "--type", "Refund", "12", "x"}, "<to-id>: " + noTransactionID,
		},
		"a negative ID": {
			[]string{"tools", "link-transactions", "--type", "Refund", "--", "-12", "7"}, "<from-id>: " + noTransactionID,
		},
		"the ID 0": {[]string{"tools", "link-transactions", "--type", "Refund", "0", "7"}, "<from-id>: " + noTransactionID},
		"an ID that is too large": {
			[]string{"tools", "link-transactions", "--type", "Refund", "12", "2147483647"}, "<to-id>: " + noTransactionID,
		},
		"a flag in quotes with an ID": {
			[]string{"tools", "link-transactions", "--type", "Refund", "12", "7 --dry-run"}, "--dry-run",
		},
		"a flag in quotes with the type": {
			[]string{"tools", "link-transactions", "--type", "Refund --dry-run", "12", "7"},
			"the flag --dry-run is part of the value of --type",
		},
		"--batch":        {[]string{"tools", "link-transactions", "--batch"}, "--batch not supported"},
		"--print-fields": {[]string{"tools", "link-transactions", "--print-fields"}, "not defined: -print-fields"},
		"--all":          {[]string{"tools", "link-transactions", "--all"}, "not defined: -all"},
		"a switch for the type": {
			[]string{"tools", "link-transactions", "12", "7", "--type", "--dry-run"}, "flag needs an argument: -type",
		},
		"--read-only behind the IDs": {
			[]string{"tools", "link-transactions", "--type", "Refund", "12", "7", "--read-only"},
			"global flags go before the command",
		},
		"--dry-run twice": {[]string{"tools", "link-transactions", "--dry-run", "--dry-run=false"}, "more than once"},
	} {
		s.Run(name, func() {
			stdout, err := s.run(s.T().Context(), tc.args...)

			s.Require().ErrorIs(err, apperror.ErrUsage)
			s.Require().ErrorContains(err, tc.text)
			s.Empty(stdout)
			s.Empty(s.got)
		})
	}
}

func TestToolsWire(t *testing.T) {
	suite.Run(t, new(ToolsWireSuite))
}
