// Command cmd runs the site.
package main

import (
	"log"

	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/server"
)

func main() {
	if err := server.Run(); err != nil {
		log.Fatal("ERROR: ", err)
	}
}
