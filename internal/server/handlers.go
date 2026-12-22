package server

import (
	"log/slog"
	"net/http"
	"net/http/pprof"
)

// NewAPIHandler returns the API handler: the probes outside the middleware chain, everything else inside it.
// routes registers the API routes on the API mux, or is nil if there are none; routes registered on it run through
// the chain (request ID, access log, metrics, recoverer).
func NewAPIHandler(
	logger *slog.Logger, metrics *Metrics, readiness *Readiness, routes func(mux *http.ServeMux),
) http.Handler {
	api := http.NewServeMux()
	if routes != nil {
		routes(api)
	}
	// Order matters: RequestID replaces the request. Every middleware from AccessLog inwards must pass the request
	// on unchanged, because Metrics reads the pattern the mux sets on it; a middleware that changes the request
	// context goes between RequestID and AccessLog. Recoverer is innermost so the others observe its 500.
	chain := Chain(api,
		RequestID(),
		AccessLog(logger),
		metrics.Middleware(),
		Recoverer(logger),
	)

	root := http.NewServeMux()
	root.Handle("GET /healthz/live", liveHandler())
	root.Handle("GET /healthz/ready", readiness.Handler())
	root.Handle("/", chain)

	return root
}

// NewInternalHandler returns the handler of the internal server: Prometheus metrics and pprof.
//
// The internal server exposes process internals and can be used to read memory contents and to burn CPU. It must
// only be reachable from inside the cluster or host, never through a public ingress or load balancer.
func NewInternalHandler(metrics *Metrics) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics.Handler())
	mux.HandleFunc("/debug/pprof/", pprof.Index)
	mux.HandleFunc("/debug/pprof/cmdline", pprof.Cmdline)
	mux.HandleFunc("/debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("/debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("/debug/pprof/trace", pprof.Trace)

	return mux
}
