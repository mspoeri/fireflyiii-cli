//go:build integration

package compose_test

import (
	"path"
	"strings"

	"github.com/mspoeri/fireflyiii-cli/cmd/internal/exitcode"
)

// requests returns the methods and paths of the requests since the last call.
func (s *WireSuite) requests() []string {
	requests := make([]string, 0, len(s.got))
	for _, got := range s.got {
		requests = append(requests, got.method+" "+strings.TrimPrefix(got.path, "/api/v1/"))
	}
	s.got = nil

	return requests
}

// TestLosses covers the updates that leave out something. The rules are covered by the unit tests of the adapter.
func (s *WireSuite) TestLosses() {
	for _, tc := range []struct{ group, path, stored, body string }{
		{
			"transactions", "transactions/7", `{"transactions":[{"transaction_journal_id":"3"}]}`,
			`{"transactions":[{"amount":"1"},{"amount":"2"}]}`,
		},
		{
			"recurrences", "recurrences/7", `{"transactions":[{"id":"3"},{"id":"4"}]}`,
			`{"transactions":[{"id":"3","amount":"1"}]}`,
		},
		{"users", "users/7", `{"role":"demo"}`, `{"role":null,"blocked":false}`},
		{"tags", "tags/food", `{"latitude":1.5}`, `{"description":"a"}`},
	} {
		s.answer = func(int) string { return `{"data":{"attributes":` + tc.stored + `}}` }
		run := func(flags ...string) error {
			stdout, err := s.run(s.T().Context(), strings.NewReader(tc.body),
				append(flags, tc.group, "update", path.Base(tc.path))...)
			s.Empty(stdout)

			return err
		}

		s.Run(tc.group+" update only reads", func() {
			err := run()

			s.Require().ErrorContains(err, "invalid request: "+tc.group+" update: the update leaves out the ")
			s.Equal(1, exitcode.Of(err))
			s.Equal([]string{"GET " + tc.path}, s.requests())
		})

		s.Run(tc.group+" update sends nothing in read-only mode", func() {
			s.Require().ErrorContains(run("--read-only"), "--read-only")
			s.Empty(s.requests())
		})

		s.Run(tc.group+" update sends nothing in a dry run", func() {
			_, err := s.run(s.T().Context(), strings.NewReader(tc.body), tc.group, "update", "--dry-run", path.Base(tc.path))

			s.Require().NoError(err)
			s.Empty(s.requests())
		})
	}
}
