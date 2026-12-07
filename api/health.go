package api

import (
	"context"
	"net/http"
	"time"
)

// HealthHandler reports whether the app can reach its database, for the
// hosting platform's health check: 200 "ok", or 503 when the ping fails.
func (a *Application) HealthHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := a.DB.PingContext(ctx); err != nil {
		a.ErroMessage.Printf("health check: %v", err)
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("database unavailable\n"))
		return
	}
	w.Write([]byte("ok\n"))
}
