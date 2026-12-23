package joinrequest

import "time"

// JoinRequest is one open request in the Team list.
type JoinRequest struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	// Kind is what they ask for: "team" or "portal".
	Kind        string    `json:"kind"`
	RequestedAt time.Time `json:"requested_at"`
}
