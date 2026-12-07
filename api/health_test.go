package api

import (
	"database/sql"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDefaultListenAddr(t *testing.T) {
	t.Setenv("PORT", "")
	if got := defaultListenAddr(); got != ":4000" {
		t.Errorf("without PORT = %q, want :4000", got)
	}
	t.Setenv("PORT", "10000")
	if got := defaultListenAddr(); got != ":10000" {
		t.Errorf("with PORT=10000 = %q, want :10000", got)
	}
}

func TestHealthHandlerReportsDatabaseDown(t *testing.T) {
	// Nothing listens on port 1, so the ping fails fast.
	db, err := sql.Open("postgres", "host=127.0.0.1 port=1 sslmode=disable connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	app := &Application{DB: db, ErroMessage: log.New(io.Discard, "", 0)}

	rec := httptest.NewRecorder()
	app.HealthHandler(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
}
