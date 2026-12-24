package seed

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

func TestFormatLocation(t *testing.T) {
	title := cases.Title(language.English)
	for raw, want := range map[string]string{
		"north_carolina-usa":      "North Carolina, USA",
		"london-uk":               "London, UK",
		"playa_del_carmen-mexico": "Playa Del Carmen, Mexico",
		"saitama":                 "Saitama",
	} {
		if got := formatLocation(title, raw); got != want {
			t.Errorf("formatLocation(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestFetch(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/api", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{
			"artists":   srv.URL + "/artists",
			"locations": srv.URL + "/locations",
			"dates":     srv.URL + "/dates",
			"relation":  srv.URL + "/relation",
		})
	})
	mux.HandleFunc("/artists", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":1,"name":"Queen","members":["Freddie"]}]`))
	})
	mux.HandleFunc("/locations", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"index":[{"id":1,"locations":["london-uk"]}]}`))
	})
	mux.HandleFunc("/dates", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"index":[{"id":1,"dates":["*01-01-2030"]}]}`))
	})
	mux.HandleFunc("/relation", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"index":[{"id":1,"datesLocations":{"london-uk":["01-01-2030"]}}]}`))
	})
	mux.HandleFunc("/broken", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{
			"artists": srv.URL + "/artists", "locations": srv.URL + "/missing",
			"dates": srv.URL + "/dates", "relation": srv.URL + "/relation",
		})
	})
	mux.HandleFunc("/partial", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"artists": srv.URL + "/artists"})
	})

	data, err := Fetch(srv.URL + "/api")
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Artists) != 1 || data.Artists[0].Name != "Queen" || data.Artists[0].ExternalId != 1 {
		t.Errorf("artists = %+v", data.Artists)
	}
	if len(data.Locations) != 1 || len(data.Dates) != 1 || len(data.Relations) != 1 {
		t.Errorf("got %d locations, %d dates, %d relations; want 1 each", len(data.Locations), len(data.Dates), len(data.Relations))
	}
	if data.Relations[0].JsonData["london-uk"][0] != "01-01-2030" {
		t.Errorf("relations = %+v", data.Relations)
	}

	// A failing endpoint or a missing key must return an error, not hang.
	for _, path := range []string{"/broken", "/partial", "/nope"} {
		done := make(chan error, 1)
		go func() { _, err := Fetch(srv.URL + path); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("Fetch(%s) succeeded; want error", path)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("Fetch(%s) hung", path)
		}
	}
}
