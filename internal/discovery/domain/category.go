package domain

import (
	"regexp"
	"strings"
)

// titleWords files events by their title, since listings carry no category we
// can use. Order matters:
// "gospel concert" is Gospel, not Music.
var titleWords = []struct {
	category string
	words    *regexp.Regexp
}{
	{"Gospel", words("gospel", "worship", "praise", "church", "prayer", "jesus", "christ", "crusade", "ministry", "crossover service", "carol", "carols", "bethlehem", "faith", "bible", "convergence")},
	{"Shows", words("comedy", "stand-?up", "theatre", "theater", "stage play", "drama", "musical", "magic show", "talent show")},
	{"Movies", words("movie", "movies", "film", "films", "cinema", "screening", "premiere", "documentary")},
	{"Tech", words("tech", "developer", "developers", "devfest", "hackathon", "ai", "coding", "software", "cloud", "blockchain", "crypto", "web3")},
	{"Sports", words("football", "marathon", "run", "fitness", "padel", "padels", "yoga", "pilates", "basketball", "tournament", "gym", "hike")},
	{"Food", words("food", "brunch", "dinner", "restaurant", "tasting", "wine", "chef", "chefs", "bbq", "barbeque", "grills?", "grilled", "drunch", "feast", "supper")},
	{"Arts", words("art", "arts", "paint", "painting", "exhibition", "gallery", "poetry", "book", "craft", "photography", "fashion")},
	{"Business", words("business", "conference", "summit", "expo", "networking", "startup", "founders", "finance", "career", "entrepreneurs?")},
	{"Music", words("music", "concert", "afrobeats?", "amapiano(land)?", "jazz", "dj", "rave", "party", "cruise", "rooftop", "link-up", "detty december", "countdown", "live band", "karaoke", "festival", "fest")},
}

func words(alts ...string) *regexp.Regexp {
	return regexp.MustCompile(`(?i)\b(` + strings.Join(alts, "|") + `)\b`)
}

// GuessCategory files an event by its title; empty means it can't tell.
func GuessCategory(title string) string {
	for _, t := range titleWords {
		if t.words.MatchString(title) {
			return t.category
		}
	}
	return ""
}
