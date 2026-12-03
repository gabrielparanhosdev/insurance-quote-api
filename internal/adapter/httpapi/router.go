package httpapi

import (
	"io/fs"
	"log/slog"
	"net/http"
)

func NewRouter(creator QuoteCreator, getter QuoteGetter, docs fs.FS, logger *slog.Logger) http.Handler {
	quotes := newQuoteHandler(creator, getter, logger)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("POST /quotes", quotes.create)
	mux.HandleFunc("GET /quotes/{id}", quotes.get)
	mux.Handle("GET /docs/", docsHandler(docs))
	return mux
}

func health(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}
