package model

// The artist dataset that cmd/seed imports.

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

// writing the go routines  for my reading
type Data struct {
	Artists   []Artists
	Locations []Location
	Dates     []Date
	Relations []Relation
}
