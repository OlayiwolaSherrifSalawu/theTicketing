package discover

import (
	"math"
	"slices"
	"strings"
	"time"
)

// City is a place whose listings are fetched. The slugs name its page on
// each source; an empty slug skips that source.
type City struct {
	Key, Name, Country string // Country is the ISO code used in listings
	Eventbrite, Luma   string
	Zone               *time.Location
}

// Place is somewhere a visitor can search: a city, or an area within one.
type Place struct {
	Name     string
	Lat, Lng float64
	City     *City
}

var (
	wat = time.FixedZone("WAT", 3600)

	lagos   = &City{"lagos", "Lagos", "NG", "nigeria--lagos", "lagos", wat}
	abuja   = &City{"abuja", "Abuja", "NG", "nigeria--abuja", "", wat}
	ibadan  = &City{"ibadan", "Ibadan", "NG", "nigeria--ibadan", "", wat}
	ph      = &City{"port-harcourt", "Port Harcourt", "NG", "nigeria--port-harcourt", "", wat}
	enugu   = &City{"enugu", "Enugu", "NG", "nigeria--enugu", "", wat}
	accra   = &City{"accra", "Accra", "GH", "ghana--accra", "accra", time.UTC}
	nairobi = &City{"nairobi", "Nairobi", "KE", "kenya--nairobi", "nairobi", time.FixedZone("EAT", 3*3600)}
)

// Places is the built-in gazetteer. Coordinates are area centres, good
// enough for "within N km"; keeping them here means a visitor's search or
// location is never sent to a geocoding service.
var Places = []Place{
	{"Lagos", 6.5244, 3.3792, lagos},
	{"Yaba", 6.5095, 3.3711, lagos},
	{"Surulere", 6.4969, 3.3534, lagos},
	{"Ikeja", 6.6018, 3.3515, lagos},
	{"Maryland", 6.5715, 3.3660, lagos},
	{"Gbagada", 6.5550, 3.3870, lagos},
	{"Ojodu Berger", 6.6420, 3.3680, lagos},
	{"Agege", 6.6180, 3.3209, lagos},
	{"Festac", 6.4660, 3.2830, lagos},
	{"Lagos Island", 6.4550, 3.3941, lagos},
	{"Ikoyi", 6.4520, 3.4350, lagos},
	{"Victoria Island", 6.4281, 3.4219, lagos},
	{"Lekki", 6.4474, 3.4723, lagos},
	{"Ajah", 6.4670, 3.5720, lagos},
	{"Ikorodu", 6.6194, 3.5105, lagos},
	{"Abuja", 9.0579, 7.4951, abuja},
	{"Wuse", 9.0765, 7.4686, abuja},
	{"Garki", 9.0310, 7.4860, abuja},
	{"Maitama", 9.0880, 7.4980, abuja},
	{"Gwarinpa", 9.1090, 7.4020, abuja},
	{"Ibadan", 7.3775, 3.9470, ibadan},
	{"Port Harcourt", 4.8156, 7.0498, ph},
	{"Enugu", 6.4584, 7.5464, enugu},
	{"Accra", 5.6037, -0.1870, accra},
	{"Nairobi", -1.2864, 36.8172, nairobi},
}

// maxFromCity is how far (km) a visitor can be from a known place before
// we say we don't cover them.
const maxFromCity = 60

// FindPlace looks a name up, ignoring case and anything after a comma
// ("Yaba, Lagos").
func FindPlace(name string) (Place, bool) {
	name, _, _ = strings.Cut(name, ",")
	name = strings.TrimSpace(name)
	i := slices.IndexFunc(Places, func(p Place) bool { return strings.EqualFold(p.Name, name) })
	if i < 0 {
		return Place{}, false
	}
	return Places[i], true
}

// NearestPlace returns the known place closest to a position.
func NearestPlace(lat, lng float64) (Place, bool) {
	best, bestKm := Place{}, math.Inf(1)
	for _, p := range Places {
		if km := DistanceKm(lat, lng, p.Lat, p.Lng); km < bestKm {
			best, bestKm = p, km
		}
	}
	return best, bestKm <= maxFromCity
}

// DistanceKm is the great-circle distance between two points.
func DistanceKm(lat1, lng1, lat2, lng2 float64) float64 {
	const rad = math.Pi / 180
	a := math.Pow(math.Sin((lat2-lat1)*rad/2), 2) +
		math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Pow(math.Sin((lng2-lng1)*rad/2), 2)
	return 2 * 6371 * math.Asin(math.Min(1, math.Sqrt(a)))
}
