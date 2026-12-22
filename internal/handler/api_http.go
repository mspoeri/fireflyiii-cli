package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	nethttpmiddleware "github.com/oapi-codegen/nethttp-middleware"

	"github.com/mspoeri/fireflyiii-cli/internal/handler/api"
)

// Error codes of the error body, see the Error schema in api/openapi.yaml.
const (
	codeInvalidRequest = "invalid_request"
	codeInternal       = "internal_error"
)

// NewAPIHTTP returns the registration of all routes of api/openapi.yaml for the API mux of the server. impl is the
// one value that implements the generated StrictServerInterface for every operation of the spec; a domain component
// adds its operations as methods of that value or of a value it embeds, and does not register routes of its own.
//
// Every request to these routes is validated against the embedded spec before the handler runs, so the handler
// only sees requests that match the spec. Invalid requests get a 400 response with the Error body of the spec. The
// validation applies to these routes only; probes, metrics and pprof are not part of the spec. Because the validator
// runs first, the binding and decoding errors of the generated code cannot occur and keep the generated defaults.
func NewAPIHTTP(logger *slog.Logger, impl api.StrictServerInterface) (func(mux *http.ServeMux), error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, fmt.Errorf("load embedded spec: %w", err)
	}
	// The validator panics on a spec it cannot route; report that as an error instead.
	if _, err := gorillamux.NewRouter(spec); err != nil {
		return nil, fmt.Errorf("build router for embedded spec: %w", err)
	}

	validator := nethttpmiddleware.OapiRequestValidatorWithOptions(spec, &nethttpmiddleware.Options{
		ErrorHandlerWithOpts: func(
			ctx context.Context, err error, w http.ResponseWriter, _ *http.Request,
			opts nethttpmiddleware.ErrorHandlerOpts,
		) {
			// The error of the validator holds the schema and the rejected input; it is for the log, not for the client.
			logger.DebugContext(ctx, "request validation failed", "error", err)
			writeError(ctx, logger, w, opts.StatusCode, codeInvalidRequest, validationMessage(err))
		},
		SilenceServersWarning: true, // the spec lists a relative server URL only
	})
	strict := api.NewStrictHandlerWithOptions(impl, nil, api.StrictHTTPServerOptions{
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			logger.ErrorContext(r.Context(), "handle request", "error", err)
			writeError(r.Context(), logger, w, http.StatusInternalServerError, codeInternal, "internal server error")
		},
	})

	return func(mux *http.ServeMux) {
		api.HandlerWithOptions(strict, api.StdHTTPServerOptions{
			BaseRouter:  mux,
			Middlewares: []api.MiddlewareFunc{headAsGet(validator)},
		})
	}, nil
}

// headAsGet makes the validator treat HEAD requests like GET requests. The mux serves HEAD on every GET route, but
// the spec only lists GET. The handler also sees the GET request; the server discards the body of the response to a
// HEAD request.
func headAsGet(validator func(http.Handler) http.Handler) api.MiddlewareFunc {
	return func(next http.Handler) http.Handler {
		validated := validator(next)

		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodHead {
				r = r.Clone(r.Context())
				r.Method = http.MethodGet
			}
			validated.ServeHTTP(w, r)
		})
	}
}

// validationMessage returns a short message for the client: the parameter or body that is invalid, without the
// rejected value or the schema.
func validationMessage(err error) string {
	if requestErr, ok := errors.AsType[*openapi3filter.RequestError](err); ok {
		switch {
		case requestErr.Parameter != nil:
			return fmt.Sprintf("parameter %q in %s is invalid", requestErr.Parameter.Name, requestErr.Parameter.In)
		case requestErr.RequestBody != nil:
			return "request body is invalid"
		}
	}

	return "invalid request"
}

// writeError writes the Error body of the spec.
func writeError(ctx context.Context, logger *slog.Logger, w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(api.Error{Code: code, Message: message}); err != nil {
		logger.WarnContext(ctx, "write error response", "error", err)
	}
}
