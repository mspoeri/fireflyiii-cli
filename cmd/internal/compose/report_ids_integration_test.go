//go:build integration

package compose_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/compose/config"
	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
	"github.com/mspoeri/fireflyiii-cli/internal/cli"
	"github.com/mspoeri/fireflyiii-cli/internal/handler"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

// The entries of the server of [ReportIDSuite]. The accounts are named by their type; oneID exists as a budget, a
// category and a bill.
const (
	assetID, otherAssetID, liabilityID = "1", "2", "3"
	expenseID, revenueID, cashID       = "4", "5", "6"
	oneID                              = "7"
	refusedID                          = "8" // the server does not accept the token for this account
	missingID                          = "9"
)

const (
	reportStart, reportEnd = "2026-01-01", "2026-01-31"
	expenseTotal           = "GET /api/v1/insight/expense/total"
	exportTransactions     = "GET /api/v1/data/export/transactions"
)

// ReportIDSuite covers the IDs that select what a report contains. Firefly III ignores a wrong one and can then answer
// with the data of everything, so ff3 looks every ID up first and does not ask for the report if one is wrong.
type ReportIDSuite struct {
	suite.Suite

	server  *httptest.Server
	replies map[string]reply // by path; every other one gets an entry without a value
	got     []string         // method and path of the requests of the last run
	query   url.Values       // of the last request
}

// SetupTest starts the server, which TearDownTest closes.
func (s *ReportIDSuite) SetupTest() {
	s.replies = map[string]reply{
		"/api/v1/accounts/" + refusedID: {http.StatusUnauthorized, `{"message":"Unauthenticated."}`},
	}
	for id, kind := range map[string]string{
		assetID: "asset", otherAssetID: "asset", liabilityID: "liabilities", expenseID: "expense", revenueID: "revenue",
		cashID: "cash",
	} {
		s.replies["/api/v1/accounts/"+id] = reply{
			http.StatusOK, fmt.Sprintf(`{"data":{"type":"accounts","id":%q,"attributes":{"name":"n","type":%q}}}`, id, kind),
		}
	}
	for _, entries := range lookedUp() {
		s.replies["/api/v1/"+entries+"/"+missingID] = reply{
			http.StatusNotFound, `{"message":"Resource not found","exception":"NotFoundHttpException"}`,
		}
	}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The program waits for the answer, so nothing else touches the suite now.
		s.got, s.query = append(s.got, r.Method+" "+r.URL.Path), r.URL.Query()
		answer, ok := s.replies[r.URL.Path]
		if !ok {
			answer = reply{http.StatusOK, `{"data":{"attributes":{}}}`}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(answer.status)
		fmt.Fprint(w, answer.body)
	}))
}

func (s *ReportIDSuite) TearDownTest() { s.server.Close() }

// run forgets the requests so far and runs the CLI.
func (s *ReportIDSuite) run(stdin string, args ...string) (string, error) {
	s.T().Helper()
	s.got, s.query = nil, nil
	var stdout, stderr bytes.Buffer
	err := compose.RunCLI(s.T().Context(), &compose.CLIProcess{
		Args:      append([]string{"--url", s.server.URL, "--token", "t0k3n"}, args...),
		LookupEnv: func(string) (string, bool) { return "", false },
		ReadFile:  os.ReadFile,
		Stdin:     strings.NewReader(stdin),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})

	return stdout.String(), err
}

// report runs a report for January 2026.
func (s *ReportIDSuite) report(group, verb string, flags ...string) (string, error) {
	s.T().Helper()

	return s.run("", append([]string{group, verb, "--start", reportStart, "--end", reportEnd}, flags...)...)
}

// requireRefused requires that a run of the verb ended with exit code 1 and without output, and that the error has
// every one of the words. It returns the error text without the verb, which can have the name of a type in it.
func (s *ReportIDSuite) requireRefused(stdout string, err error, verb string, words ...string) string {
	s.T().Helper()
	s.Require().Error(err, "requests: %v", s.got)
	s.Equal(1, exitcode.Of(err), "exit code of: %v", err)
	s.Empty(stdout)
	message := strings.ReplaceAll(err.Error(), verb, "")
	for _, word := range words {
		s.Contains(message, word, "%v", err)
	}

	return message
}

// lookedUp returns the flags whose IDs are looked up. The paths of the entries have the same names.
func lookedUp() []string { return []string{"accounts", "budgets", "categories", "bills"} }

func lookup(entries, id string) string { return "GET /api/v1/" + entries + "/" + id }

// reports returns every command that looks up IDs.
func (s *ReportIDSuite) reports() []*cli.OperationSpec {
	s.T().Helper()
	operations := handler.FireflySpecs(
		compose.FireflyAdapter(slog.New(slog.DiscardHandler), config.Firefly{}).Operations())
	var reports []*cli.OperationSpec
	for i := range operations {
		if isReport(&operations[i]) {
			reports = append(reports, &operations[i])
		}
	}
	s.Require().Len(reports, 27, "26 insights and the export")

	return reports
}

func isReport(operation *cli.OperationSpec) bool {
	return operation.Group == "insight" || operation.Verb == "export-transactions"
}

// TestEveryFlag runs every command with every flag whose IDs are looked up.
func (s *ReportIDSuite) TestEveryFlag() {
	for _, operation := range s.reports() {
		for _, param := range operation.Params {
			if !slices.Contains(lookedUp(), param.Flag) {
				continue
			}
			flag := "--" + param.Flag
			id := oneID
			if param.Flag == "accounts" {
				id = assetID
			}

			s.Run(operation.Verb+" "+flag+" looks the ID up and then asks for the report", func() {
				_, err := s.report(operation.Group, operation.Verb, flag, id)

				s.Require().NoError(err)
				s.Require().Len(s.got, 2, "%v", s.got)
				s.Equal(lookup(param.Flag, id), s.got[0])
				s.Equal([]string{id}, s.query[param.Name], "the last request is the report")
			})

			s.Run(operation.Verb+" "+flag+" refuses an ID that does not exist", func() {
				stdout, err := s.report(operation.Group, operation.Verb, flag, missingID)

				s.requireRefused(stdout, err, operation.Verb, flag, missingID, "does not exist")
				s.Equal([]string{lookup(param.Flag, missingID)}, s.got)
			})
		}
	}
}

func acceptedTypes(verb string) []string {
	switch verb {
	case "export-transactions":
		return []string{"asset"}
	case "expense-expense":
		return []string{"asset", "liabilities", "expense"}
	case "income-revenue":
		return []string{"asset", "liabilities", "revenue"}
	default:
		return []string{"asset", "liabilities"}
	}
}

// TestAccountTypes runs every command with an account of every type.
func (s *ReportIDSuite) TestAccountTypes() {
	kinds := map[string]string{
		"asset": assetID, "liabilities": liabilityID, "expense": expenseID, "revenue": revenueID, "cash": cashID,
	}
	for _, operation := range s.reports() {
		accepted := acceptedTypes(operation.Verb)
		for kind, id := range kinds {
			if slices.Contains(accepted, kind) {
				s.Run(operation.Verb+" takes the type "+kind, func() {
					_, err := s.report(operation.Group, operation.Verb, "--accounts", id)

					s.Require().NoError(err)
					s.Require().Len(s.got, 2, "%v", s.got)
					s.Equal(lookup("accounts", id), s.got[0])
				})

				continue
			}

			s.Run(operation.Verb+" refuses the type "+kind, func() {
				stdout, err := s.report(operation.Group, operation.Verb, "--accounts", id)

				message := s.requireRefused(stdout, err, operation.Verb,
					append([]string{"--accounts", id, kind}, accepted...)...)
				for other := range kinds {
					if other != kind && !slices.Contains(accepted, other) {
						s.NotContains(message, other, "neither found nor accepted")
					}
				}
				s.Equal([]string{lookup("accounts", id)}, s.got)
			})
		}
	}
}

func (s *ReportIDSuite) TestSeveralIDs() {
	s.Run("every ID is looked up once, before the report, also with --read-only", func() {
		_, err := s.run("", "--read-only", "insight", "expense-bill", "--start", reportStart, "--end", reportEnd,
			"--accounts", assetID, "--bills", oneID, "--accounts", liabilityID, "--accounts", assetID, "--bills", oneID)

		s.Require().NoError(err)
		s.Require().Len(s.got, 4, "%v", s.got)
		s.ElementsMatch([]string{
			lookup("accounts", assetID), lookup("accounts", liabilityID), lookup("bills", oneID),
		}, s.got[:3])
		s.Equal("GET /api/v1/insight/expense/bill", s.got[3])
		s.Equal(url.Values{
			"start": {reportStart}, "end": {reportEnd}, "accounts[]": {assetID, liabilityID, assetID},
			"bills[]": {oneID, oneID},
		}, s.query)
	})

	s.Run("the export looks up every ID of its list once", func() {
		list := assetID + ", " + otherAssetID + "," + assetID

		_, err := s.report("data", "export-transactions", "--accounts", list)

		s.Require().NoError(err)
		s.Require().Len(s.got, 3, "%v", s.got)
		s.ElementsMatch([]string{lookup("accounts", assetID), lookup("accounts", otherAssetID)}, s.got[:2])
		s.Equal(exportTransactions, s.got[2])
		s.Equal([]string{list}, s.query["accounts"])
	})

	s.Run("one wrong ID among right ones is enough", func() {
		stdout, err := s.report("insight", "expense-total", "--accounts", assetID, "--accounts", missingID)
		s.requireRefused(stdout, err, "expense-total", "--accounts", missingID, "does not exist")
		s.NotContains(s.got, expenseTotal)

		stdout, err = s.report("data", "export-transactions", "--accounts", assetID+","+liabilityID)
		s.requireRefused(stdout, err, "export-transactions", "--accounts", liabilityID, "liabilities")
		s.NotContains(s.got, exportTransactions)
	})

	// The path of a lookup takes smaller numbers than the flag, but the message must be about the flag.
	s.Run("an ID that is too large for a path is refused by the name of the flag", func() {
		const large = "3000000000"

		stdout, err := s.report("insight", "expense-total", "--accounts", large)

		s.Require().ErrorContains(err, "--accounts")
		s.Require().ErrorContains(err, large)
		s.Empty(stdout)
		s.NotContains(s.got, expenseTotal)
	})
}

// TestFailedLookup has a lookup that says nothing about the ID, so the message must not blame it.
func (s *ReportIDSuite) TestFailedLookup() {
	for _, command := range [][]string{{"insight", "expense-total"}, {"data", "export-transactions"}} {
		s.Run(command[1]+" reports a refused token like every command", func() {
			stdout, err := s.report(command[0], command[1], "--accounts", refusedID)

			s.Require().ErrorIs(err, port.ErrUnauthorized)
			s.Require().EqualError(err, "firefly api: request not sent, a lookup failed: "+
				"unauthorized: Unauthenticated.; check the access token")
			s.Equal(1, exitcode.Of(err))
			s.Empty(stdout)
			s.Equal([]string{lookup("accounts", refusedID)}, s.got)
		})
	}
}

// TestBatch has wrong lines between right ones. The first and the last line have the same ID, which is looked up for
// each of them.
func (s *ReportIDSuite) TestBatch() {
	line := func(name, id string) string {
		return fmt.Sprintf(`{"query":{"start":%q,"end":%q,%q:[%s]}}`, reportStart, reportEnd, name, id) + "\n"
	}
	stdin := line("accounts[]", assetID) + line("accounts[]", missingID) + line("accounts[]", revenueID) +
		line("bills[]", missingID) + line("accounts[]", refusedID) + line("accounts[]", assetID)

	stdout, err := s.run(stdin, "insight", "expense-bill", "--batch")

	s.Require().ErrorContains(err, "batch failed")
	s.Equal(1, exitcode.Of(err))
	const report = "GET /api/v1/insight/expense/bill"
	s.Equal([]string{
		lookup("accounts", assetID), report,
		lookup("accounts", missingID),
		lookup("accounts", revenueID),
		lookup("bills", missingID),
		lookup("accounts", refusedID),
		lookup("accounts", assetID), report,
	}, s.got)

	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	want := []struct {
		result, kind string
		words        []string // in the error
	}{
		{"ok", "json", nil},
		{"failed", "not-found", []string{"accounts", missingID, "does not exist"}},
		{"invalid", "invalid-request", []string{"accounts", revenueID, "revenue", "asset", "liabilities"}},
		{"failed", "not-found", []string{"bills", missingID, "does not exist"}},
		{"failed", "unauthorized", []string{"not sent", "Unauthenticated."}},
		{"ok", "json", nil},
	}
	s.Require().Len(lines, len(want), stdout)
	for i, w := range want {
		var got struct {
			Result string `json:"result"`
			Kind   string `json:"kind"`
			Error  string `json:"error"`
		}
		s.Require().NoError(json.Unmarshal([]byte(lines[i]), &got))
		s.Equal(w.result, got.Result, lines[i])
		s.Equal(w.kind, got.Kind, lines[i])
		s.Equal(w.words == nil, got.Error == "", lines[i])
		for _, word := range w.words {
			s.Contains(got.Error, word, lines[i])
		}
	}
}

// TestNoLookup covers the IDs that are sent as they are.
func (s *ReportIDSuite) TestNoLookup() {
	dates := []string{"--start", reportStart, "--end", reportEnd}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{append([]string{"insight", "expense-total"}, dates...), expenseTotal},
		{append([]string{"data", "export-transactions"}, dates...), exportTransactions},
		{
			append([]string{"insight", "expense-tag", "--tags", missingID}, dates...), "GET /api/v1/insight/expense/tag",
		},
		{append([]string{"insight", "income-tag", "--tags", missingID}, dates...), "GET /api/v1/insight/income/tag"},
		{
			append([]string{"insight", "transfer-tag", "--tags", missingID}, dates...), "GET /api/v1/insight/transfer/tag",
		},
		{[]string{"rules", "test", "--accounts", missingID, "1"}, "GET /api/v1/rules/1/test"},
		{[]string{"rules", "fire", "--accounts", missingID, "1"}, "POST /api/v1/rules/1/trigger"},
		{[]string{"rule-groups", "test", "--accounts", missingID, "1"}, "GET /api/v1/rule-groups/1/test"},
		{[]string{"rule-groups", "fire", "--accounts", missingID, "1"}, "POST /api/v1/rule-groups/1/trigger"},
		{
			append([]string{"chart", "get-account-overview", "--accounts", missingID}, dates...),
			"GET /api/v1/chart/account/overview",
		},
	} {
		s.Run(strings.Join(tc.args, " "), func() {
			_, err := s.run("", tc.args...)

			s.Require().NoError(err)
			s.Equal([]string{tc.want}, s.got)
		})
	}
}

func TestReportIDs(t *testing.T) {
	suite.Run(t, new(ReportIDSuite))
}
