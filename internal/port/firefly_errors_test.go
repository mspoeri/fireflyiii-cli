//go:build unit

package port_test

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/port"
)

type FireflyErrorsSuite struct {
	suite.Suite
}

func (s *FireflyErrorsSuite) TestInvalidRequestError() {
	err := &port.InvalidRequestError{Param: "page", Reason: "no"}

	s.Require().EqualError(err, "invalid request: no")
	s.Require().ErrorIs(err, port.ErrInvalidRequest)
}

func (s *FireflyErrorsSuite) TestTransportError() {
	cause := errors.New("reset")
	err := &port.TransportError{Cause: cause}

	s.Require().EqualError(err, "transport: reset")
	s.Require().ErrorIs(err, port.ErrTransport)
	s.Require().ErrorIs(err, cause)
}

func (s *FireflyErrorsSuite) TestResponseError() {
	err := &port.ResponseError{Kind: port.ErrNotFound, Message: "gone"}
	s.Require().EqualError(err, "not found")
	s.Require().ErrorIs(err, port.ErrNotFound)
	s.Require().NotErrorIs(err, port.ErrServer)
}

func TestFireflyErrors(t *testing.T) {
	suite.Run(t, new(FireflyErrorsSuite))
}
