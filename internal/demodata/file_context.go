package demodata

// segmentContext is what a demo file says about one of its strings, as a
// parser stores it at upload: its key and the developer's notes.
type segmentContext struct {
	key   string
	notes []string
}

// fileContexts holds, by file name and then by source text, the context the
// editor's Context section shows. A file missing here has none, like a
// format with no keys.
var fileContexts = map[string]map[string]segmentContext{
	fileBooking: {
		"Find your next getaway.":     {key: "search.hero.title"},
		"Where would you like to go?": {key: "search.destination.placeholder"},
		"Check-in":                    {key: "search.dates.check_in"},
		"Check-out":                   {key: "search.dates.check_out"},
		"2 adults, 1 room":            {key: "search.guests.summary"},
		"Search":                      {key: "search.submit", notes: []string{"Button label. Keep it to one word."}},
		// The segment editor-sidebar.png features.
		"Free cancellation until 24 hours before check-in.": {key: "offer.cancellation.free_until", notes: []string{
			"Shown under the price on every room card.",
			"The number of hours comes from the hotel's policy: keep it as it is.",
		}},
		"Breakfast included":                      {key: "offer.breakfast"},
		"Only {count} rooms left at this price!":  {key: "offer.scarcity", notes: []string{"{count} is between 1 and 5."}},
		"Total for {nights} nights":               {key: "price.total"},
		"Taxes and fees included.":                {key: "price.taxes_note"},
		"Continue to payment":                     {key: "checkout.continue"},
		"Pay now":                                 {key: "checkout.pay_now"},
		"Pay at the property":                     {key: "checkout.pay_later"},
		"Your booking is confirmed.":              {key: "confirmation.title"},
		"We sent the details to {email}.":         {key: "confirmation.email_sent"},
		"Manage my booking":                       {key: "confirmation.manage"},
		"Add to calendar":                         {key: "confirmation.add_to_calendar"},
		"Earn 250 Nordwind Miles with this stay.": {key: "loyalty.miles_earned", notes: []string{"Nordwind Miles is a brand name: never translate it."}},
		"Something went wrong. Please try again.": {key: "error.generic"},
		"This room is no longer available.":       {key: "error.room_unavailable"},
		"Show map":                                {key: "results.show_map"},
		"Guest rating: {score} / 10":              {key: "results.rating"},
		"Sort by price":                           {key: "results.sort.price"},
		"Sort by rating":                          {key: "results.sort.rating"},
		"Filters":                                 {key: "results.filters"},
	},
}
