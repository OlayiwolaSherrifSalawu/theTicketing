// Package database connects to PostgreSQL and applies the migrations.
package database

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/joho/godotenv"
	"github.com/lib/pq"
)

// Migrations is the folder of migrations, relative to the project root.
const Migrations = "database"

// Open connects using environment variables and applies every pending
// migration in Migrations, so it must run from the project root.
func Open(envFile string) (*sql.DB, error) {
	conn, err := connector(envFile)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(conn)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connecting to the database: %w", err)
	}
	if err := Migrate(db, Migrations); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Migrate applies every pending migration in dir.
func Migrate(db *sql.DB, dir string) error {
	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		return err
	}
	m, err := migrate.NewWithDatabaseInstance("file://"+dir, "postgres", driver)
	if err != nil {
		return err
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("applying migrations: %w", err)
	}
	return nil
}

// connector builds a Postgres connector from environment variables
// (Host, Port, User, Password, Database). envFile is loaded first if it
// exists; a missing file is fine, so containers can pass plain env vars.
// Variables already set in the environment win over the file.
func connector(envFile string) (*pq.Connector, error) {
	if err := godotenv.Load(envFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("loading %s: %w", envFile, err)
	}
	port, _ := strconv.Atoi(os.Getenv("Port"))
	host := os.Getenv("Host")
	user := os.Getenv("User")
	password := os.Getenv("Password")
	database := os.Getenv("Database")
	// "prefer" uses TLS when the server offers it and falls back to plain
	// connections otherwise (as the local compose Postgres requires).
	sslMode := pq.SSLModePrefer
	if v := os.Getenv("SSLMode"); v != "" {
		sslMode = pq.SSLMode(v)
	}
	cfg := pq.Config{
		Host:           host,
		Port:           uint16(port),
		User:           user,
		ConnectTimeout: 5 * time.Second,
		Password:       password,
		Database:       database,
		SSLMode:        sslMode,
	}
	c, err := pq.NewConnectorConfig(cfg)
	if err != nil {
		return nil, err
	}
	return c, nil
}
