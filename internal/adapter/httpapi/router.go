package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
)

type healthResponse struct {
	Status string `json:"status"`
}

func NewRouter(creator QuoteCreator, getter QuoteGetter, checks map[string]ReadinessCheck, docs fs.FS, logger *slog.Logger) http.Handler {
	quotes := newQuoteHandler(creator, getter, logger)

	mux := http.NewServeMux()
	mux.HandleFunc(healthRoute, health)
	mux.HandleFunc(readyRoute, readiness(checks, logger))
	mux.HandleFunc("POST /quotes", quotes.create)
	mux.HandleFunc("GET /quotes/{id}", quotes.get)
	mux.Handle("GET /docs/", docsHandler(docs))
	return withRequestID(withAccessLog(logger, withSecurityHeaders(mux)))
}

func health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "ok"})
}
