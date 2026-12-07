package data

import (
	"testing"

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
