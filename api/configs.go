package api

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	accountsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/app"
	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	accountsdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/postgres"
	discoveryapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/app"
	discoverydb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/sites"
	ticketingapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/app"
	ticketingdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
	"github.com/joho/godotenv"
	"github.com/lib/pq"
)

type AppInterface interface {
	Run()
}

type Application struct {
	Port          string
	ErroMessage   *log.Logger
	InfoLogger    *log.Logger
	DB            *sql.DB
	Accounts      *accountsapp.Service
	Ticketing     *ticketingapp.Service
	Discovery     *discoveryapp.Service
	Templates     web.TemplateCache
	SecureCookies bool
}

// NewApplication wires the app together. jwtSecret must be at least
// accountsapp.MinSecretLen bytes.
func NewApplication(db *sql.DB, jwtSecret string) (*Application, error) {
	tokens, err := accountsapp.NewTokens(jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("%w (set the JWT environment variable)", err)
	}
	templateCache, err := web.NewTemplateCache()
	if err != nil {
		return nil, err
	}

	errLog := log.New(os.Stderr, "ERROR: \t", log.Ldate|log.Ltime|log.Lshortfile)
	infoLog := log.New(os.Stdout, "INFO:  \t", log.Ldate|log.Ltime)
	return &Application{
		DB: db,
		Accounts: &accountsapp.Service{
			Users:     &accountsdb.Users{DB: db},
			Tokens:    tokens,
			Moderator: accounts.NewModerator(os.Getenv("AdminEmail")),
		},
		Ticketing: &ticketingapp.Service{Events: &ticketingdb.Events{DB: db}, Bookings: &ticketingdb.Bookings{DB: db}},
		Discovery: &discoveryapp.Service{
			Listings: &discoverydb.Listings{DB: db},
			Links:    &discoverydb.Links{DB: db},
			Finder:   sites.NewFetcher(),
			Pages:    sites.NewLinkReader(),
			Log:      infoLog,
		},
		Templates:     templateCache,
		SecureCookies: os.Getenv("CookieSecure") != "false",
		InfoLogger:    infoLog,
		ErroMessage:   errLog,
	}, nil
}
func NewAppInterface(s *Application) AppInterface {
	return s
}

func (a *Application) Run() {
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	flag.StringVar(&a.Port, "port", defaultListenAddr(), "listen address")
	flag.Parse()

	serve := http.Server{
		Addr:     a.Port,
		Handler:  a.routers(),
		ErrorLog: a.ErroMessage,
		// Bound how long a slow or stalled client can hold a connection.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	serveErr := make(chan error, 1)
	go func() {
		a.InfoLogger.Printf("started server on %s\n", a.Port)
		serveErr <- serve.ListenAndServe()
	}()
	select {
	case err := <-serveErr:
		// Exit instead of idling, so a host can restart the process.
		a.ErroMessage.Fatal(err)
	case <-quit:
	}
	a.InfoLogger.Println("Shutting down server..")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := serve.Shutdown(ctx)
	if err != nil {
		a.ErroMessage.Fatal(err)
		return
	}
	a.InfoLogger.Println("Server shutdown properly")
}

// defaultListenAddr is ":$PORT" when the host sets PORT (as Render and most
// platforms do), else ":4000". PORT is the HTTP port; the database port is
// the separate, case-sensitive Port variable.
func defaultListenAddr() string {
	if p := os.Getenv("PORT"); p != "" {
		return ":" + p
	}
	return ":4000"
}

// CreateConnection builds a Postgres connector from environment variables
// (Host, Port, User, Password, Database). envFile is loaded first if it
// exists; a missing file is fine, so containers can pass plain env vars.
// Variables already set in the environment win over the file.
func CreateConnection(envFile string) (*pq.Connector, error) {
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
