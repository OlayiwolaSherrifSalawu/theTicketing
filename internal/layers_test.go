package internal

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestLayers keeps each area's rules free of web and database code: domain
// and app packages may not import those, nor any outer layer.
func TestLayers(t *testing.T) {
	const module = "github.com/OlayiwolaSherrifSalawu/theTicketing.git/"
	files, _ := filepath.Glob("*/*/*.go")
	checked := 0
	for _, file := range files {
		area, rest, _ := strings.Cut(filepath.ToSlash(file), "/")
		layer, _, _ := strings.Cut(rest, "/")
		if layer != "domain" && layer != "app" {
			continue
		}
		checked++
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range f.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			own := strings.HasPrefix(path, module)
			ownDomain := path == module+"internal/"+area+"/domain"
			if path == "net/http" || path == "html/template" || path == "database/sql" || path == "github.com/lib/pq" ||
				own && !(layer == "app" && ownDomain) {
				t.Errorf("%s must not import %s", file, path)
			}
		}
	}
	if checked == 0 {
		t.Fatal("found no domain or app files to check")
	}
}

// TestWebHasNoQueries keeps database code out of the web layer: it may only
// reach a store through an area's app package.
func TestWebHasNoQueries(t *testing.T) {
	files, _ := filepath.Glob("web/*.go")
	if len(files) == 0 {
		t.Fatal("found no web files to check")
	}
	for _, file := range files {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range f.Imports {
			path, _ := strconv.Unquote(spec.Path.Value)
			if path == "database/sql" || path == "github.com/lib/pq" || strings.HasSuffix(path, "/postgres") || strings.HasSuffix(path, "internal/database") {
				t.Errorf("%s must not import %s", file, path)
			}
		}
	}
}
