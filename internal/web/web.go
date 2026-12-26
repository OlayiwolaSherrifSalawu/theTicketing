// Package web is everything people and API clients reach over HTTP: routes,
// pages and the JSON API. It turns requests into calls on the areas' app
// layers and their answers into responses. It holds no rules and no queries.
package web

import (
	"context"
	"log"

	accountsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/accounts/app"
	discoveryapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/discovery/app"
	friendsapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/friends/app"
	ticketingapp "github.com/OlayiwolaSherrifSalawu/theTicketing.git/internal/ticketing/app"
	"github.com/OlayiwolaSherrifSalawu/theTicketing.git/web"
)

// Application serves the site. Every field up to the loggers must be set.
type Application struct {
	Accounts      *accountsapp.Service
	Ticketing     *ticketingapp.Service
	Discovery     *discoveryapp.Service
	Friends       *friendsapp.Service
	Templates     web.TemplateCache
	PingDB        func(context.Context) error // for the health check
	InfoLogger    *log.Logger
	ErroMessage   *log.Logger
	SecureCookies bool   // send cookies over https only
	ContactEmail  string // shown on the terms and privacy pages; may be empty
}
