package httpapi

import (
	"net/http"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const serverOperation = "http.server"

var untracedPaths = map[string]bool{
	"/health":  true,
	"/ready":   true,
	"/metrics": true,
}

func withTracing(next http.Handler) http.Handler {
	return otelhttp.NewHandler(next, serverOperation,
		otelhttp.WithRouteTracking(),
		otelhttp.WithFilter(func(r *http.Request) bool { return !untracedPaths[r.URL.Path] }),
	)
}
