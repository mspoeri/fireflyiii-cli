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
	for want, err := range map[string]*port.InvalidRequestError{
		"invalid request: no JSON value":  {Reason: "no JSON value"},
		"invalid request: query page: no": {Param: "page", Reason: "no"},
		"invalid request: path id: no":    {Arg: "id", Reason: "no"},
	} {
		s.Require().EqualError(err, want)
		s.Require().ErrorIs(err, port.ErrInvalidRequest)
	}
}

func (s *FireflyErrorsSuite) TestTransportError() {
	cause := errors.New("reset")
	err := &port.TransportError{Cause: cause}

	s.Require().EqualError(err, "transport: reset")
	s.Require().ErrorIs(err, port.ErrTransport)
	s.Require().ErrorIs(err, cause)
}

func (s *FireflyErrorsSuite) TestResponseError() {
	s.Require().EqualError(&port.ResponseError{Kind: port.ErrServer}, "server error")
	err := &port.ResponseError{Kind: port.ErrNotFound, Message: "gone"}
	s.Require().EqualError(err, "not found: gone")
	s.Require().ErrorIs(err, port.ErrNotFound)
	s.Require().NotErrorIs(err, port.ErrServer)
}

func TestFireflyErrors(t *testing.T) {
	suite.Run(t, new(FireflyErrorsSuite))
}
