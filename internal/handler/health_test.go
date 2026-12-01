package handler_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portfolio-brian-backend/internal/handler"
)

type stubPinger struct {
	err error
}

func (s stubPinger) Ping(ctx context.Context) error {
	return s.err
}

func TestHealthHandlerCheck(t *testing.T) {
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))

	tests := []struct {
		name         string
		pinger       handler.DBPinger
		wantStatus   int
		wantBodyStat string
		wantBodyDB   string
		forbidSubstr string
	}{
		{
			name:         "healthy database",
			pinger:       stubPinger{err: nil},
			wantStatus:   http.StatusOK,
			wantBodyStat: "ok",
			wantBodyDB:   "ok",
		},
		{
			name:         "database ping error does not leak internal error",
			pinger:       stubPinger{err: errors.New("dial tcp 10.0.0.1:5432: secret connection error")},
			wantStatus:   http.StatusServiceUnavailable,
			wantBodyStat: "degraded",
			wantBodyDB:   "unavailable",
			forbidSubstr: "secret connection error",
		},
		{
			name:         "nil pinger returns degraded",
			pinger:       nil,
			wantStatus:   http.StatusServiceUnavailable,
			wantBodyStat: "degraded",
			wantBodyDB:   "unavailable",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := handler.NewHealthHandler(tc.pinger, logger, 2*time.Second)

			req := httptest.NewRequest(http.MethodGet, "/health", nil)
			rec := httptest.NewRecorder()
			h.Check(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if gotCT := rec.Header().Get("Content-Type"); !strings.Contains(gotCT, "application/json") {
				t.Errorf("Content-Type = %q, want application/json", gotCT)
			}

			rawBody := rec.Body.String()
			if tc.forbidSubstr != "" && strings.Contains(rawBody, tc.forbidSubstr) {
				t.Fatalf("response leaked internal error detail %q: %s", tc.forbidSubstr, rawBody)
			}

			var resp struct {
				Status    string `json:"status"`
				Database  string `json:"database"`
				Timestamp string `json:"timestamp"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			if resp.Status != tc.wantBodyStat {
				t.Errorf("status field = %q, want %q", resp.Status, tc.wantBodyStat)
			}
			if resp.Database != tc.wantBodyDB {
				t.Errorf("database field = %q, want %q", resp.Database, tc.wantBodyDB)
			}
			if _, err := time.Parse(time.RFC3339, resp.Timestamp); err != nil {
				t.Errorf("timestamp %q is not valid RFC3339: %v", resp.Timestamp, err)
			}
		})
	}
}
