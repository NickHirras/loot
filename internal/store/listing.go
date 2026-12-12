package store

// Listing contains only public store metadata. A user-chosen watch name
// remains independent of the store title, even after a rebrand.
type Listing struct {
	Day         string `json:"day"`
	Title       string `json:"title"`
	Positioning string `json:"positioning"`
	Genre       string `json:"genre"`
}

type ListingChange struct {
	Day         string `json:"day"`
	PreviousDay string `json:"previous_day"`
	Field       string `json:"field"`
	Before      string `json:"before"`
	After       string `json:"after"`
}

// scanListing compares each field with its own last nonempty reading.
// A partial response is not a removal or a price change. The dates bound
// the interval of observation, not the publisher's actual release date.
func (t *RadarTarget) scanListing() {
	if t.Kind != "apple" && t.Kind != "googleplay" {
		return
	}
	type reading struct{ value, day string }
	var version, price, title, positioning, genre reading
	for _, p := range t.History {
		compare := func(field string, last *reading, value string) {
			if value == "" {
				return
			}
			if last.value != "" && last.value != value {
				t.Changes = append(t.Changes, ListingChange{p.Day, last.day, field, last.value, value})
			}
			*last = reading{value, p.Day}
		}
		compare("version", &version, p.Version)
		compare("price", &price, p.Price)
		compare("title", &title, p.Title)
		compare("positioning", &positioning, p.Positioning)
		compare("genre", &genre, p.Genre)
		if p.Title != "" {
			t.Listing = &Listing{p.Day, p.Title, p.Positioning, p.Genre}
		}
	}
}
