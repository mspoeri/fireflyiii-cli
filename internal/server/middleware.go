package server

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"time"
)

// RequestIDHeader carries the request ID on requests and responses.
const RequestIDHeader = "X-Request-ID"

const maxRequestIDLength = 128

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Chain wraps h in mws. The first middleware is the outermost.
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for _, mw := range slices.Backward(mws) {
		h = mw(h)
	}

	return h
}

type requestIDKey struct{}

// RequestIDFromContext returns the request ID stored by the RequestID middleware, or "".
func RequestIDFromContext(ctx context.Context) string {
	id, ok := ctx.Value(requestIDKey{}).(string)
	if !ok {
		return ""
	}

	return id
}

// RequestID takes the request ID from the X-Request-ID header or generates one, stores it in the request context
// and echoes it on the response. Incoming IDs that are too long or contain characters other than printable ASCII
// are replaced.
func RequestID() Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get(RequestIDHeader)
			if !validRequestID(id) {
				id = rand.Text()
			}
			w.Header().Set(RequestIDHeader, id)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey{}, id)))
		})
	}
}

func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLength {
		return false
	}
	for _, c := range []byte(id) {
		if c < 0x21 || c > 0x7e {
			return false
		}
	}

	return true
}

// AccessLog logs one line per request after it completed.
func AccessLog(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := wrapWriter(w)
			next.ServeHTTP(sw, r)

			logger.InfoContext(r.Context(), "request",
				"request_id", RequestIDFromContext(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"route", r.Pattern,
				"status", sw.Status(),
				"bytes", sw.bytes,
				"duration", time.Since(start),
				"remote_addr", r.RemoteAddr,
			)
		})
	}
}

// Recoverer turns a panic in the wrapped handler into a logged 500 response. It must sit inside AccessLog and
// Metrics so they observe the 500.
func Recoverer(logger *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, sw := r.Context(), wrapWriter(w)
			defer func() {
				if rec := recover(); rec != nil {
					handlePanic(ctx, logger, sw, rec)
				}
			}()
			next.ServeHTTP(sw, r)
		})
	}
}

func handlePanic(ctx context.Context, logger *slog.Logger, sw *statusWriter, rec any) {
	if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		panic(rec)
	}
	logger.ErrorContext(ctx, "panic in handler",
		"request_id", RequestIDFromContext(ctx),
		"panic", rec,
		"stack", string(debug.Stack()),
	)
	if sw.wroteHeader {
		return
	}
	http.Error(sw, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

// statusWriter records the status code and the number of bytes written.
type statusWriter struct {
	http.ResponseWriter

	status      int
	bytes       int64
	wroteHeader bool
}

// wrapWriter wraps w once; nested middlewares share one recorder.
func wrapWriter(w http.ResponseWriter) *statusWriter {
	if sw, ok := w.(*statusWriter); ok {
		return sw
	}

	return &statusWriter{ResponseWriter: w}
}

// Status returns the response status, 200 if the handler wrote nothing.
func (w *statusWriter) Status() int {
	if !w.wroteHeader {
		return http.StatusOK
	}

	return w.status
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wroteHeader && code >= http.StatusOK {
		w.status, w.wroteHeader = code, true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.status, w.wroteHeader = http.StatusOK, true
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)

	return n, err
}

// Unwrap lets [http.ResponseController] reach Flusher and friends of the underlying writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
