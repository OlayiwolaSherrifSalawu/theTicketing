package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"path"
	"time"
)

//go:embed templates
var templateFS embed.FS

// funcs are the helpers every template can call. Dates are rendered in
// UTC on the server; a small script in base.tmpl rewrites <time> elements
// into the viewer's own timezone.
var funcs = template.FuncMap{
	"price":     Price,
	"isoTime":   func(t time.Time) string { return t.UTC().Format(time.RFC3339) },
	"dateLabel": func(t time.Time) string { return t.UTC().Format("Mon, Jan 2, 2006") },
	"timeLabel": func(t time.Time) string { return t.UTC().Format("3:04 PM") + " UTC" },
	"part":      func(p Poster, kind, layout string) posterPart { return posterPart{p, kind, p.At.Format(layout)} },
	"upTo": func(n int) []int {
		s := make([]int, n)
		for i := range s {
			s[i] = i + 1
		}
		return s
	},
}

// Poster is the date shown in place of a missing picture. Local ones are
// moved to the viewer's timezone by the script in base.tmpl; the others are
// dates without a time, which are the same everywhere.
type Poster struct {
	At    time.Time
	Local bool
}

type posterPart struct {
	Poster
	Kind, Text string
}

// Price formats an amount in cents for display; zero is "Free".
func Price(cents int) string {
	if cents <= 0 {
		return "Free"
	}
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}

// TemplateCache holds one fully-parsed template set per page, keyed by
// filename (e.g. "signup.tmpl"). Each set already includes the shared base
// layout and every partial, so rendering never touches the filesystem again
// after startup.
//
// Trade-off: because parsing happens once, editing a .tmpl file has no
// effect until the process restarts. Air's file watcher already restarts
// the binary on any source change, so in this project that restart is
// effectively free — but it's worth knowing this cache is not for hot
// reload without it.
type TemplateCache map[string]*template.Template

// NewTemplateCache walks templates/pages, and for each page parses it
// together with the base layout and every partial. A page template only
// needs to define "title" and "content"; partials (like "signup_form") are
// available to every page for free.
func NewTemplateCache() (TemplateCache, error) {
	cache := TemplateCache{}

	pages, err := fs.Glob(templateFS, "templates/pages/*.tmpl")
	if err != nil {
		return nil, err
	}

	for _, page := range pages {
		name := path.Base(page)

		ts, err := template.New(name).Funcs(funcs).ParseFS(
			templateFS,
			"templates/base.tmpl",
			"templates/partials/*.tmpl",
			page,
		)
		if err != nil {
			return nil, fmt.Errorf("parsing template %s: %w", name, err)
		}

		cache[name] = ts
	}

	return cache, nil
}

// Render writes the full page (base layout + content block) for a normal
// GET request / full page load.
func (tc TemplateCache) Render(w http.ResponseWriter, status int, page string, data map[string]any) error {
	return tc.execute(w, status, page, "base", data)
}

// RenderPartial writes a single named block from a page's template set
// without the surrounding layout — this is what an htmx response swaps in.
func (tc TemplateCache) RenderPartial(w http.ResponseWriter, status int, page, block string, data any) error {
	return tc.execute(w, status, page, block, data)
}

func (tc TemplateCache) execute(w http.ResponseWriter, status int, page, block string, data any) error {
	ts, ok := tc[page]
	if !ok {
		return fmt.Errorf("template %q does not exist in cache", page)
	}

	// Render into a buffer first, not straight to w. If ExecuteTemplate
	// fails partway through (e.g. a nil map field), writing directly to w
	// would already have sent a 200 status and a half-built HTML page —
	// the client sees a broken UI with no error. Buffering lets us bail
	// out cleanly and let the caller send a proper 500 instead.
	buf := new(bytes.Buffer)
	if err := ts.ExecuteTemplate(buf, block, data); err != nil {
		return err
	}

	w.WriteHeader(status)
	_, err := buf.WriteTo(w)
	return err
}
