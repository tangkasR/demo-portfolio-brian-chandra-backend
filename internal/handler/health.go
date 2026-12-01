// Package handler implements HTTP handlers that validate requests and delegate to services.
package handler

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

const defaultHealthCheckTimeout = 3 * time.Second

// DBPinger checks database reachability for readiness and health probes.
type DBPinger interface {
	Ping(ctx context.Context) error
}

// HealthHandler serves the /health endpoint.
type HealthHandler struct {
	pinger  DBPinger
	logger  *slog.Logger
	timeout time.Duration
}

type healthResponse struct {
	Status    string `json:"status"`
	Database  string `json:"database"`
	Timestamp string `json:"timestamp"`
}

// NewHealthHandler constructs a HealthHandler with a bounded database ping timeout.
func NewHealthHandler(pinger DBPinger, logger *slog.Logger, timeout time.Duration) *HealthHandler {
	if timeout <= 0 {
		timeout = defaultHealthCheckTimeout
	}
	return &HealthHandler{
		pinger:  pinger,
		logger:  logger,
		timeout: timeout,
	}
}

// Check verifies service and Neon PostgreSQL availability without exposing internal error details.
func (h *HealthHandler) Check(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC().Format(time.RFC3339)

	if h.pinger == nil {
		if h.logger != nil {
			h.logger.ErrorContext(r.Context(), "health check failed: database pinger is nil")
		}
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{
			Status:    "degraded",
			Database:  "unavailable",
			Timestamp: now,
		})
		return
	}

	pingCtx, cancel := context.WithTimeout(r.Context(), h.timeout)
	defer cancel()

	if err := h.pinger.Ping(pingCtx); err != nil {
		if h.logger != nil {
			h.logger.ErrorContext(r.Context(), "health check database ping failed", "error", err)
		}
		writeJSON(w, http.StatusServiceUnavailable, healthResponse{
			Status:    "degraded",
			Database:  "unavailable",
			Timestamp: now,
		})
		return
	}

	writeJSON(w, http.StatusOK, healthResponse{
		Status:    "ok",
		Database:  "ok",
		Timestamp: now,
	})
}
