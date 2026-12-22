package handler

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/mspoeri/fireflyiii-cli/internal/handler/api"
)

// greetingHTTP implements the operations of api/openapi.yaml. It is an example without a domain behind it; a real
// handler holds the domain service it calls.
type greetingHTTP struct{}

// GetGreeting implements api.StrictServerInterface.
func (greetingHTTP) GetGreeting(
	_ context.Context, request api.GetGreetingRequestObject,
) (api.GetGreetingResponseObject, error) {
	return api.GetGreeting200JSONResponse{Message: "Hello, " + request.Name}, nil
}

// NewGreetingHTTP returns the registration of the routes of api/openapi.yaml for the API mux of the server, served by
// the example greeting handler. See NewAPIHTTP.
func NewGreetingHTTP(logger *slog.Logger) (func(mux *http.ServeMux), error) {
	return NewAPIHTTP(logger, greetingHTTP{})
}
