// Command seed loads the groupie artist dataset into the database as
// artists and free events. It is safe to run repeatedly.
package main

import (
	"context"
	"flag"
	"log"
	"time"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/database"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/seed"
)

func main() {
	source := flag.String("source", seed.GroupieAPI, "index URL of the artist dataset")
	envFile := flag.String("env", "config.env", "optional env file with database settings")
	flag.Parse()

	db, err := database.Open(*envFile)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	dataset, err := seed.Fetch(*source)
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	artists, events, err := seed.Save(ctx, db, dataset)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("seeded %d new artists and %d events (%d artists in source)", artists, events, len(dataset.Artists))
}
