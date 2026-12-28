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

func (s *ToolsFailureSuite) TearDownSubTest() { s.server.Close() }

// run returns the output and the text of the error, which is empty without one.
func (s *ToolsFailureSuite) run(args ...string) (string, string) {
	s.T().Helper()
	var stdout bytes.Buffer
	err := compose.RunCLI(s.T().Context(), compose.CLIProcess{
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
}

func TestToolsFailure(t *testing.T) {
	suite.Run(t, new(ToolsFailureSuite))
}
