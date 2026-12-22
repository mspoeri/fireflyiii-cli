//go:build unit

package handler_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/mspoeri/fireflyiii-cli/internal/handler/api"
)

type GreetingHTTPSuite struct {
	suite.Suite
}

func (s *GreetingHTTPSuite) TestValidRequests() {
	for _, name := range []string{"Ada", "a", "Ada_Lovelace-1", strings.Repeat("a", 32)} {
		s.Run("name "+name, func() {
			rec := get(s.T(), silentGreetingMux(s.T()), "/v1/greetings/"+name)

			s.Equal(http.StatusOK, rec.Code)
			s.Equal("application/json", rec.Header().Get("Content-Type"))
			var body api.Greeting
			s.Require().NoError(json.Unmarshal(rec.Body.Bytes(), &body))
			s.Equal("Hello, "+name, body.Message)
		})
	}
}

func TestGreetingHTTP(t *testing.T) {
	suite.Run(t, new(GreetingHTTPSuite))
}
