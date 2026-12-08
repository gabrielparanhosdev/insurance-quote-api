package httpapi

import (
	"cmp"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

const healthRoute = "GET /health"

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(body []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(body)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func withAccessLog(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}

		next.ServeHTTP(recorder, r)

		level := observability.LevelInformational
		switch r.Pattern {
		case healthRoute, readyRoute, metricsRoute:
			level = observability.LevelDebug
		}
		logger.Log(r.Context(), level, "request completed",
			observability.MsgID("http.request"),
			"method", r.Method,
			"route", route(r),
			"path", r.URL.Path,
			"status", cmp.Or(recorder.status, http.StatusOK),
			"duration_ms", float64(time.Since(started).Microseconds())/1000,
		)
	})
}

func route(r *http.Request) string {
	_, path, found := strings.Cut(r.Pattern, " ")
	if !found {
		return r.Pattern
	}
	return path
}
