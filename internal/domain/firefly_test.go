//go:build unit

package domain_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/domain"
	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

var (
	errCheck    = errors.New("check")
	errValidate = errors.New("validate")
	errCall     = errors.New("call")
)

func operations() []port.FireflyOperation {
	return []port.FireflyOperation{{ID: "read"}, {ID: "change", Changes: true}}
}

// fakeAPI answers every call with an error of its own and records the requests.
type fakeAPI struct{ got []string }

func (*fakeAPI) Operations() []port.FireflyOperation { return operations() }

func (*fakeAPI) Check() error { return errCheck }

func (f *fakeAPI) Validate(req port.FireflyRequest) error {
	f.got = append(f.got, "validate "+req.OperationID)

	return errValidate
}

func (f *fakeAPI) Call(_ context.Context, req port.FireflyRequest) (port.FireflyResult, error) {
	f.got = append(f.got, "call "+req.OperationID)

	return port.FireflyResult{Kind: port.ResultJSON}, errCall
}

func (f *fakeAPI) IgnoredSearchOperators(query string) []string {
	f.got = append(f.got, "operators "+query)

	return []string{"foo"}
}

type FireflySuite struct {
	suite.Suite
}

func (s *FireflySuite) TestFirefly() {
	s.Run("passes requests, results and errors through", func() {
		api := &fakeAPI{}
		svc := domain.NewFirefly(api, domain.FireflyOptions{})

		s.Equal(operations(), svc.Operations())
		s.Require().ErrorIs(svc.Check(), errCheck)
		s.Require().ErrorIs(svc.Validate(port.FireflyRequest{OperationID: "a"}), errValidate)
		result, err := svc.Call(s.T().Context(), port.FireflyRequest{OperationID: "change"})
		s.Require().ErrorIs(err, errCall)
		s.Equal(port.ResultJSON, result.Kind)
		s.Equal([]string{"foo"}, svc.IgnoredSearchOperators("foo:1"))
		s.Equal([]string{"validate a", "call change", "operators foo:1"}, api.got)
		s.Require().NoError(svc.Allow("change"))
	})
}

func (s *FireflySuite) TestReadOnly() {
	api := &fakeAPI{}
	svc := domain.NewFirefly(api, domain.FireflyOptions{ReadOnly: true})

	s.Run("refuses what changes something, and what it does not know", func() {
		for _, id := range []string{"change", "unknown"} {
			s.Require().ErrorIs(svc.Allow(id), domain.ErrReadOnly)
			_, err := svc.Call(s.T().Context(), port.FireflyRequest{OperationID: id})
			s.Require().ErrorIs(err, domain.ErrReadOnly)
		}
		s.Empty(api.got)
	})

	s.Run("allows what changes nothing, and every check", func() {
		s.Require().NoError(svc.Allow("read"))
		_, err := svc.Call(s.T().Context(), port.FireflyRequest{OperationID: "read"})
		s.Require().ErrorIs(err, errCall)
		s.Require().ErrorIs(svc.Validate(port.FireflyRequest{OperationID: "change"}), errValidate)
		s.Equal([]string{"call read", "validate change"}, api.got)
	})
}

func TestFirefly(t *testing.T) {
	suite.Run(t, new(FireflySuite))
}
