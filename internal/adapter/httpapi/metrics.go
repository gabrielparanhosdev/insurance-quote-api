package httpapi

import (
	"cmp"
	"net/http"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

const metricsRoute = "GET /metrics"

func withMetrics(metrics *observability.Metrics, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}

		next.ServeHTTP(recorder, r)

		metrics.ObserveRequest(r.Method, route(r), cmp.Or(recorder.status, http.StatusOK), time.Since(started))
	})
}
