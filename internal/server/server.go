// Package server puts the site together: it connects the areas to their
// stores, hands them to the web layer, and runs the result.
package server

import (
	"cmp"
	"context"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	accountsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/app"
	accounts "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/domain"
	accountsdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/database"
	discoveryapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/app"
	discoverydb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/sites"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/email"
	friendsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/app"
	friendsdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/google"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/seed"
	ticketingapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/app"
	ticketingdb "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/postgres"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/web"
	views "github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
)

// New connects each area to its database store and the web layer. jwtSecret
// must be at least accountsapp.MinSecretLen bytes.
func New(db *sql.DB, jwtSecret string) (*web.Application, error) {
	tokens, err := accountsapp.NewTokens(jwtSecret)
	if err != nil {
		return nil, fmt.Errorf("%w (set the JWT environment variable)", err)
	}
	templates, err := views.NewTemplateCache()
	if err != nil {
		return nil, err
	}
	infoLog := log.New(os.Stdout, "INFO:  \t", log.Ldate|log.Ltime)
	errorLog := log.New(os.Stderr, "ERROR: \t", log.Ldate|log.Ltime|log.Lshortfile)
	members := &accountsapp.Service{
		Users:     &accountsdb.Users{DB: db, BeforeDelete: ticketingdb.RemoveMember},
		Tokens:    tokens,
		Moderator: accounts.NewModerator(os.Getenv("AdminEmail")),
		SiteURL:   siteURL(),
		Log:       errorLog,
	}
	if key, from := os.Getenv("BrevoAPIKey"), os.Getenv("EmailFrom"); key != "" && from != "" {
		members.Mail = email.NewBrevo(key, from)
	}
	if id, secret := os.Getenv("GoogleClientID"), os.Getenv("GoogleClientSecret"); id != "" && secret != "" {
		members.Google = google.New(id, secret, siteURL())
	}
	return &web.Application{
		Accounts:  members,
		Ticketing: &ticketingapp.Service{Events: &ticketingdb.Events{DB: db}, Bookings: &ticketingdb.Bookings{DB: db}},
		Discovery: &discoveryapp.Service{
			Listings: &discoverydb.Listings{DB: db},
			Links:    &discoverydb.Links{DB: db},
			Finder:   sites.NewFetcher(),
			Pages:    sites.NewLinkReader(),
			Log:      infoLog,
		},
		Friends:       &friendsapp.Service{Store: &friendsdb.Store{DB: db}},
		Templates:     templates,
		PingDB:        db.PingContext,
		InfoLogger:    infoLog,
		ErroMessage:   errorLog,
		SecureCookies: os.Getenv("CookieSecure") != "false",
		ContactEmail:  os.Getenv("ContactEmail"),
	}, nil
}

// Run serves the site until the process is asked to stop.
func Run() error {
	db, err := database.Open("config.env")
	if err != nil {
		return err
	}
	defer db.Close()
	// After Open, which loads config.env: PORT may be set there.
	addr := flag.String("port", defaultListenAddr(), "listen address")
	flag.Parse()

	app, err := New(db, os.Getenv("JWT"))
	if err != nil {
		return err
	}
	if os.Getenv("SeedDemo") == "true" {
		seedDemo(app)
	}
	return serve(app, *addr)
}

func serve(app *web.Application, addr string) error {
	srv := http.Server{
		Addr:     addr,
		Handler:  app.Routes(),
		ErrorLog: app.ErroMessage,
		// Bound how long a slow or stalled client can hold a connection.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	serveErr := make(chan error, 1)
	go func() {
		app.InfoLogger.Printf("started server on %s\n", addr)
		serveErr <- srv.ListenAndServe()
	}()
	select {
	case err := <-serveErr:
		// Exit instead of idling, so a host can restart the process.
		return err
	case <-quit:
	}
	app.InfoLogger.Println("Shutting down server..")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return err
	}
	app.InfoLogger.Println("Server shutdown properly")
	return nil
}

// seedDemo stocks a demo deployment with sample events. A failure is logged
// rather than fatal: the site still works without them.
func seedDemo(app *web.Application) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	n, err := seed.Demo(ctx, app.Accounts.Users, app.Ticketing.Events, time.Now())
	if err != nil {
		app.ErroMessage.Printf("seeding demo events: %v", err)
		return
	}
	app.InfoLogger.Printf("demo: published %d sample events", n)
}

// siteURL is the address that links in emails, and Google, point back to. It never comes from a
// request, whose Host header anyone can forge. Render sets
// RENDER_EXTERNAL_URL by itself.
func siteURL() string {
	return cmp.Or(os.Getenv("SiteURL"), os.Getenv("RENDER_EXTERNAL_URL"), "http://localhost:4000")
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
