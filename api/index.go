// Package handler provides the Vercel Serverless Function HTTP entrypoint.
package handler

import (
	"net/http"

	"portfolio-brian-backend/internal/app"
)

// Handler dispatches incoming Vercel Serverless requests through the shared application router.
func Handler(w http.ResponseWriter, r *http.Request) {
	application, err := app.GetShared()
	if err != nil || application == nil || application.Handler == nil {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"service initialization failed"}`))
		return
	}

	application.Handler.ServeHTTP(w, r)
}
