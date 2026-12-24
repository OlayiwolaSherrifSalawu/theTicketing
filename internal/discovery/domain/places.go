package domain

import (
	"math"
	"regexp"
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
	wat  = time.FixedZone("WAT", 1*3600)
	cat  = time.FixedZone("CAT", 2*3600)
	sast = time.FixedZone("SAST", 2*3600)
	eat  = time.FixedZone("EAT", 3*3600)

	lagos     = &City{"lagos", "Lagos", "NG", "nigeria--lagos", "lagos", wat}
	abuja     = &City{"abuja", "Abuja", "NG", "nigeria--abuja", "", wat}
	ibadan    = &City{"ibadan", "Ibadan", "NG", "nigeria--ibadan", "", wat}
	ph        = &City{"port-harcourt", "Port Harcourt", "NG", "nigeria--port-harcourt", "", wat}
	enugu     = &City{"enugu", "Enugu", "NG", "nigeria--enugu", "", wat}
	abeokuta  = &City{"abeokuta", "Abeokuta", "NG", "nigeria--abeokuta", "", wat}
	beninCity = &City{"benin-city", "Benin City", "NG", "nigeria--benin-city", "", wat}
	ilorin    = &City{"ilorin", "Ilorin", "NG", "nigeria--ilorin", "", wat}
	kaduna    = &City{"kaduna", "Kaduna", "NG", "nigeria--kaduna", "", wat}
	kano      = &City{"kano", "Kano", "NG", "nigeria--kano", "", wat}
	jos       = &City{"jos", "Jos", "NG", "nigeria--jos", "", wat}
	owerri    = &City{"owerri", "Owerri", "NG", "nigeria--owerri", "", wat}
	uyo       = &City{"uyo", "Uyo", "NG", "nigeria--uyo", "", wat}
	calabar   = &City{"calabar", "Calabar", "NG", "nigeria--calabar", "", wat}
	warri     = &City{"warri", "Warri", "NG", "nigeria--warri", "", wat}
	asaba     = &City{"asaba", "Asaba", "NG", "nigeria--asaba", "", wat}
	onitsha   = &City{"onitsha", "Onitsha", "NG", "nigeria--onitsha", "", wat}
	awka      = &City{"awka", "Awka", "NG", "nigeria--awka", "", wat}
	aba       = &City{"aba", "Aba", "NG", "nigeria--aba", "", wat}
	akure     = &City{"akure", "Akure", "NG", "nigeria--akure", "", wat}
	osogbo    = &City{"osogbo", "Osogbo", "NG", "nigeria--osogbo", "", wat}
	ife       = &City{"ife", "Ile-Ife", "NG", "nigeria--ile-ife", "", wat}
	adoEkiti  = &City{"ado-ekiti", "Ado-Ekiti", "NG", "nigeria--ado-ekiti", "", wat}
	makurdi   = &City{"makurdi", "Makurdi", "NG", "nigeria--makurdi", "", wat}
	lokoja    = &City{"lokoja", "Lokoja", "NG", "nigeria--lokoja", "", wat}
	minna     = &City{"minna", "Minna", "NG", "nigeria--minna", "", wat}
	bauchi    = &City{"bauchi", "Bauchi", "NG", "nigeria--bauchi", "", wat}
	maiduguri = &City{"maiduguri", "Maiduguri", "NG", "nigeria--maiduguri", "", wat}
	sokoto    = &City{"sokoto", "Sokoto", "NG", "nigeria--sokoto", "", wat}

	accra        = &City{"accra", "Accra", "GH", "ghana--accra", "accra", time.UTC}
	kumasi       = &City{"kumasi", "Kumasi", "GH", "ghana--kumasi", "", time.UTC}
	nairobi      = &City{"nairobi", "Nairobi", "KE", "kenya--nairobi", "nairobi", eat}
	mombasa      = &City{"mombasa", "Mombasa", "KE", "kenya--mombasa", "", eat}
	kampala      = &City{"kampala", "Kampala", "UG", "uganda--kampala", "", eat}
	darEsSalaam  = &City{"dar-es-salaam", "Dar es Salaam", "TZ", "tanzania--dar-es-salaam", "", eat}
	kigali       = &City{"kigali", "Kigali", "RW", "rwanda--kigali", "", cat}
	johannesburg = &City{"johannesburg", "Johannesburg", "ZA", "south-africa--johannesburg", "", sast}
	pretoria     = &City{"pretoria", "Pretoria", "ZA", "south-africa--pretoria", "", sast}
	capeTown     = &City{"cape-town", "Cape Town", "ZA", "south-africa--cape-town", "capetown", sast}
	durban       = &City{"durban", "Durban", "ZA", "south-africa--durban", "", sast}
)

// Places is the built-in gazetteer. Coordinates are area centres, good
// enough for "within N km"; keeping them here means a visitor's search or
// location is never sent to a geocoding service. Each city comes first,
// followed by its areas, and names are unique.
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
	{"Ebute Metta", 6.4880, 3.3790, lagos},
	{"Mushin", 6.5270, 3.3540, lagos},
	{"Oshodi", 6.5550, 3.3430, lagos},
	{"Isolo", 6.5380, 3.3230, lagos},
	{"Ogba", 6.6250, 3.3400, lagos},
	{"Magodo", 6.6170, 3.3810, lagos},
	{"Ketu", 6.5980, 3.3870, lagos},
	{"Egbeda", 6.5920, 3.2910, lagos},
	{"Apapa", 6.4490, 3.3590, lagos},
	{"Ojo", 6.4580, 3.1580, lagos},
	{"Badagry", 6.4150, 2.8810, lagos},
	{"Sangotedo", 6.4700, 3.6330, lagos},
	{"Ibeju-Lekki", 6.4430, 3.9000, lagos},
	{"Epe", 6.5840, 3.9830, lagos},
	{"Abuja", 9.0579, 7.4951, abuja},
	{"Wuse", 9.0765, 7.4686, abuja},
	{"Garki", 9.0310, 7.4860, abuja},
	{"Maitama", 9.0880, 7.4980, abuja},
	{"Gwarinpa", 9.1090, 7.4020, abuja},
	{"Asokoro", 9.0430, 7.5160, abuja},
	{"Jabi", 9.0640, 7.4230, abuja},
	{"Utako", 9.0690, 7.4410, abuja},
	{"Lugbe", 8.9830, 7.3680, abuja},
	{"Kubwa", 9.1550, 7.3220, abuja},
	{"Lokogoma", 8.9800, 7.4550, abuja},
	{"Ibadan", 7.3775, 3.9470, ibadan},
	{"Bodija", 7.4350, 3.9130, ibadan},
	{"Port Harcourt", 4.8156, 7.0498, ph},
	{"Enugu", 6.4584, 7.5464, enugu},
	{"Abeokuta", 7.1475, 3.3619, abeokuta},
	{"Benin City", 6.3350, 5.6037, beninCity},
	{"Ilorin", 8.4966, 4.5421, ilorin},
	{"Kaduna", 10.5105, 7.4165, kaduna},
	{"Kano", 12.0022, 8.5920, kano},
	{"Jos", 9.8965, 8.8583, jos},
	{"Owerri", 5.4836, 7.0333, owerri},
	{"Uyo", 5.0377, 7.9128, uyo},
	{"Calabar", 4.9757, 8.3417, calabar},
	{"Warri", 5.5544, 5.7932, warri},
	{"Asaba", 6.1980, 6.7310, asaba},
	{"Onitsha", 6.1498, 6.7857, onitsha},
	{"Awka", 6.2107, 7.0744, awka},
	{"Aba", 5.1066, 7.3667, aba},
	{"Akure", 7.2571, 5.2058, akure},
	{"Osogbo", 7.7827, 4.5418, osogbo},
	{"Ile-Ife", 7.4905, 4.5521, ife},
	{"Ado-Ekiti", 7.6233, 5.2209, adoEkiti},
	{"Makurdi", 7.7337, 8.5214, makurdi},
	{"Lokoja", 7.8023, 6.7333, lokoja},
	{"Minna", 9.6152, 6.5478, minna},
	{"Bauchi", 10.3158, 9.8442, bauchi},
	{"Maiduguri", 11.8333, 13.1500, maiduguri},
	{"Sokoto", 13.0059, 5.2476, sokoto},
	{"Accra", 5.6037, -0.1870, accra},
	{"Tema", 5.6698, -0.0166, accra},
	{"Osu", 5.5560, -0.1820, accra},
	{"East Legon", 5.6360, -0.1610, accra},
	{"Kumasi", 6.6885, -1.6244, kumasi},
	{"Nairobi", -1.2864, 36.8172, nairobi},
	{"Westlands", -1.2676, 36.8108, nairobi},
	{"Karen", -1.3197, 36.7070, nairobi},
	{"Mombasa", -4.0435, 39.6682, mombasa},
	{"Kampala", 0.3476, 32.5825, kampala},
	{"Dar es Salaam", -6.7924, 39.2083, darEsSalaam},
	{"Kigali", -1.9441, 30.0619, kigali},
	{"Johannesburg", -26.2041, 28.0473, johannesburg},
	{"Sandton", -26.1076, 28.0567, johannesburg},
	{"Soweto", -26.2485, 27.8540, johannesburg},
	{"Pretoria", -25.7479, 28.2293, pretoria},
	{"Cape Town", -33.9249, 18.4241, capeTown},
	{"Durban", -29.8587, 31.0218, durban},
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

// PlaceIn finds a known place named in an address, trying the parts in
// order. Within one part an area beats its city: "Yaba, Lagos" is Yaba.
func PlaceIn(parts ...string) (Place, bool) {
	for _, part := range parts {
		var city *Place
		for i, p := range Places {
			if !words(regexp.QuoteMeta(p.Name)).MatchString(part) {
				continue
			}
			if p.Name != p.City.Name {
				return p, true
			}
			if city == nil {
				city = &Places[i]
			}
		}
		if city != nil {
			return *city, true
		}
	}
	return Place{}, false
}
