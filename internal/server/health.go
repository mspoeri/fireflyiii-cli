package server

import (
	"net/http"
	"sync/atomic"
)

// Readiness tracks whether the server accepts traffic. It starts not ready.
type Readiness struct {
	ready atomic.Bool
}

// Set marks the server as ready or not ready.
func (r *Readiness) Set(ready bool) { r.ready.Store(ready) }

// Ready reports whether the server accepts traffic.
func (r *Readiness) Ready() bool { return r.ready.Load() }

// Handler answers 200 while ready and 503 otherwise.
func (r *Readiness) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if r.Ready() {
			http.Error(w, "ready", http.StatusOK)

			return
		}
		http.Error(w, "not ready", http.StatusServiceUnavailable)
	})
}

// liveHandler answers 200 as long as the process serves requests.
func liveHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "alive", http.StatusOK)
	})
}
