package api

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/pkg/data"
)

func Run() {
	errLog := log.New(os.Stderr, "ERROR: \t", log.Ldate|log.Ltime)

	conn, err := CreateConnection("config.env")
	if err != nil {
		errLog.Fatal(err)
	}
	db, err := OpenDb(conn)
	if err != nil {
		errLog.Fatal(err)
	}
	defer db.Close()

	if err := RunDBMigration(db); err != nil {
		errLog.Fatal(err)
	}
	app, err := NewApplication(db, os.Getenv("JWT"))
	if err != nil {
		errLog.Fatal(err)
	}
	if os.Getenv("SeedDemo") == "true" {
		seedDemo(app, errLog)
	}

	NewAppInterface(app).Run()
}

// seedDemo stocks a demo deployment with sample events. A failure is logged
// rather than fatal: the site still works without them.
func seedDemo(app *Application, errLog *log.Logger) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	n, err := data.SeedDemo(ctx, app.Accounts.Users, app.Ticketing.Events, time.Now())
	if err != nil {
		errLog.Printf("seeding demo events: %v", err)
		return
	}
	app.InfoLogger.Printf("demo: published %d sample events", n)
}
