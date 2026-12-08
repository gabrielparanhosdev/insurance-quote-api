package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

type healthResponse struct {
	Status string `json:"status"`
}

func NewRouter(creator QuoteCreator, getter QuoteGetter, checks map[string]ReadinessCheck, docs fs.FS, logger *slog.Logger, metrics *observability.Metrics) http.Handler {
	quotes := newQuoteHandler(creator, getter, logger)

	mux := http.NewServeMux()
	mux.HandleFunc(healthRoute, health)
	mux.HandleFunc(readyRoute, readiness(checks, logger))
	mux.Handle(metricsRoute, metrics.Handler())
	mux.HandleFunc("POST /quotes", quotes.create)
	mux.HandleFunc("GET /quotes/{id}", quotes.get)
	mux.Handle("GET /docs/", docsHandler(docs))
	return withTracing(withRequestID(withAccessLog(logger, withMetrics(metrics, withSecurityHeaders(otelhttp.RouteMiddleware(mux))))))
}

func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}
