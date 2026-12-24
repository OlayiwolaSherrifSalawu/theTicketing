package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/lib/pq"
)

type contexK string

func OpenDb(dsn *pq.Connector) (*sql.DB, error) {
	db := sql.OpenDB(dsn)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("%w: %v", OPENING_POOL_FAILED, err)
	}
	return db, nil
}

// MigrationsSource is where RunDBMigration reads migrations from,
// relative to the working directory. Tests in other directories override it.
var MigrationsSource = "file://database"

// RunDBMigration applies every pending migration in MigrationsSource.
func RunDBMigration(db *sql.DB) error {
	dbd, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		return err
	}
	migra, err := migrate.NewWithDatabaseInstance(MigrationsSource, "postgres", dbd)
	if err != nil {
		return err
	}
	if err := migra.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("%w: %v", MIGRATION_FAILED, err)
	}
	return nil
}

// getToken returns the raw JWT from the Authorization header (API
// clients) or, failing that, the access cookie (browsers).
func (a *Application) getToken(r *http.Request) string {
	if auth := r.Header.Get("Authorization"); auth != "" {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	if cookie, err := r.Cookie("access"); err == nil {
		return cookie.Value
	}
	return ""
}

func extractUserFromContext(ctx context.Context) (string, bool) {
	val, ok := ctx.Value(ct).(string)
	return val, ok && val != ""
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

// decodeJSON reads a JSON body of at most maxBytes into dst.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	return json.NewDecoder(r.Body).Decode(dst)
}
