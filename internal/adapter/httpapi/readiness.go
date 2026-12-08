package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/gabrielparanhosdev/insurance-quote-api/internal/observability"
)

const (
	readyRoute       = "GET /ready"
	readinessTimeout = 2 * time.Second
	statusReady      = "ready"
	statusNotReady   = "not_ready"
	checkUp          = "up"
	checkDown        = "down"
)

type ReadinessCheck func(ctx context.Context) error

type readinessResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks"`
}

func readiness(checks map[string]ReadinessCheck, logger *slog.Logger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
		defer cancel()

		status := http.StatusOK
		response := readinessResponse{Status: statusReady, Checks: make(map[string]string, len(checks))}
		for name, check := range checks {
			response.Checks[name] = checkUp
			if err := check(ctx); err != nil {
				logger.WarnContext(ctx, "readiness check failed", observability.MsgID("readiness.check_failed"), "check", name, "error", err)
				response.Checks[name] = checkDown
				response.Status = statusNotReady
				status = http.StatusServiceUnavailable
			}
		}
		writeJSON(w, status, response)
	}
}
