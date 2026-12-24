// Package seed fills the database with events to look at: the sample events
// of a demo deployment, and the groupie artist dataset that cmd/seed imports.
package seed

type Artists struct {
	ArtistId     string   `json:"-"`
	Name         string   `json:"name"`
	CreationDate string   `json:"creationDate"`
	Image        string   `json:"image"`
	Members      []string `json:"members"`
	ExternalId   int      `json:"id"`
	FirstAlbum   string   `json:"firstAlbum"`
}

type Location struct {
	Id        int      `json:"id"`
	Locations []string `json:"locations"`
}

type Date struct {
	Id    int      `json:"id"`
	Dates []string `json:"dates"`
}

type Relation struct {
	Id       int
	JsonData map[string][]string `json:"datesLocations"`
}

// Dataset is everything the artist API publishes.
type Dataset struct {
	Artists   []Artists
	Locations []Location
	Dates     []Date
	Relations []Relation
}
