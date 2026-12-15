// Package datetimeformat stores how the app writes dates and times: the date
// order, the clock and the time zone. The organization sets the default
// (owner/admin) and each person may choose their own, which wins when set.
// 'auto' follows the browser's locale or zone. The browser does the
// formatting; the server only stores and validates the choice.
package datetimeformat

import (
	"encoding/json"
	"net/http"
	"time"
	// Zone names are checked against the Go release's own zone database, so
	// the answer does not depend on the zone files of the image.
	_ "time/tzdata"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// Date orders and clocks the app offers. Keep in step with the CHECK
// constraints on tenants and users, and with web/src/lib/datetime-format.ts.
var (
	dateFormats = map[string]bool{"auto": true, "dmy": true, "mdy": true, "ymd": true}
	timeFormats = map[string]bool{"auto": true, "24h": true, "12h": true}
)

const (
	badDate = "date_format must be 'auto', 'dmy', 'mdy' or 'ymd'"
	badTime = "time_format must be 'auto', '24h' or '12h'"
	badZone = "time_zone must be 'auto' or an IANA time zone name such as 'Europe/Berlin'"
)

// maxZoneLen matches the CHECK constraint on tenants and users.
const maxZoneLen = 64

// validZone accepts 'auto' (the browser's zone) or an IANA zone name. "Local"
// is the server's own zone, which means nothing to the browser.
func validZone(z string) bool {
	if z == "auto" {
		return true
	}
	if z == "" || z == "Local" || len(z) > maxZoneLen {
		return false
	}
	_, err := time.LoadLocation(z)
	return err == nil
}

// Handler serves the date and time format routes.
type Handler struct{ queries db.Querier }

func NewHandler(q db.Querier) *Handler { return &Handler{queries: q} }

// optionalZone is a request's time_zone that tells a missing field (keep the
// stored zone) from an explicit null.
type optionalZone struct {
	Set   bool
	Value *string
}

// UnmarshalJSON runs only when the field is in the body, null included.
func (o *optionalZone) UnmarshalJSON(b []byte) error {
	o.Set = true
	return json.Unmarshal(b, &o.Value)
}

// orgRequest is the organization's default; a missing time_zone keeps the stored one.
type orgRequest struct {
	DateFormat string       `json:"date_format"`
	TimeFormat string       `json:"time_format"`
	TimeZone   optionalZone `json:"time_zone"`
}

// userRequest is a person's own choice: null follows the organization, and a
// missing time_zone keeps the stored one.
type userRequest struct {
	DateFormat *string      `json:"date_format"`
	TimeFormat *string      `json:"time_format"`
	TimeZone   optionalZone `json:"time_zone"`
}

// Format is one date order, clock and time zone.
type Format struct {
	DateFormat string `json:"date_format"`
	TimeFormat string `json:"time_format"`
	TimeZone   string `json:"time_zone"`
}

// UserFormat is a person's own choice; null follows the organization.
type UserFormat struct {
	DateFormat *string `json:"date_format"`
	TimeFormat *string `json:"time_format"`
	TimeZone   *string `json:"time_zone"`
}

// Response is what every route answers: the organization's default, the
// person's own choice and the one the app uses.
type Response struct {
	Org       Format     `json:"org"`
	User      UserFormat `json:"user"`
	Effective Format     `json:"effective"`
}

func responseFrom(row db.GetDateTimeFormatRow) Response {
	org := Format{DateFormat: row.OrgDateFormat, TimeFormat: row.OrgTimeFormat, TimeZone: row.OrgTimeZone}
	eff := org
	if row.UserDateFormat != nil {
		eff.DateFormat = *row.UserDateFormat
	}
	if row.UserTimeFormat != nil {
		eff.TimeFormat = *row.UserTimeFormat
	}
	if row.UserTimeZone != nil {
		eff.TimeZone = *row.UserTimeZone
	}
	return Response{
		Org:       org,
		User:      UserFormat{DateFormat: row.UserDateFormat, TimeFormat: row.UserTimeFormat, TimeZone: row.UserTimeZone},
		Effective: eff,
	}
}

func (h *Handler) respond(w http.ResponseWriter, r *http.Request) {
	row, err := h.queries.GetDateTimeFormat(r.Context(), db.GetDateTimeFormatParams{
		TenantID: auth.TenantIDFromContext(r.Context()),
		UserID:   auth.UserIDFromContext(r.Context()),
	})
	if err != nil {
		httputil.DBError(w, err, "date and time format")
		return
	}
	httputil.Data(w, responseFrom(row))
}

// HandleGet answers GET /api/datetime-format. Any member.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) { h.respond(w, r) }

// HandleUpdateOrg answers PUT /api/org/datetime-format: the organization's
// default. Owner/admin, gated at the route.
func (h *Handler) HandleUpdateOrg(w http.ResponseWriter, r *http.Request) {
	var req orgRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if !dateFormats[req.DateFormat] {
		httputil.BadRequest(w, badDate)
		return
	}
	if !timeFormats[req.TimeFormat] {
		httputil.BadRequest(w, badTime)
		return
	}
	// A time_zone in the body must name a zone; null is refused, since the
	// organization always has one.
	if req.TimeZone.Set && (req.TimeZone.Value == nil || !validZone(*req.TimeZone.Value)) {
		httputil.BadRequest(w, badZone)
		return
	}
	if err := h.queries.UpdateTenantDateTimeFormat(r.Context(), db.UpdateTenantDateTimeFormatParams{
		TenantID:   auth.TenantIDFromContext(r.Context()),
		DateFormat: req.DateFormat,
		TimeFormat: req.TimeFormat,
		TimeZone:   req.TimeZone.Value,
	}); err != nil {
		logging.Error(r.Context(), err, "saving the organization's date and time format failed", "datetimeformat.update_org_failed")
		httputil.ServerError(w, "save", "date and time format")
		return
	}
	h.respond(w, r)
}

// HandleUpdateMe answers PUT /api/datetime-format/me: the caller's own
// choice, which follows them into every organization. Any member. An
// operator logged in as an organization can't save it, as with the profile:
// the session's user is the operator.
func (h *Handler) HandleUpdateMe(w http.ResponseWriter, r *http.Request) {
	if claims, ok := auth.ClaimsFromContext(r.Context()); ok && claims != nil && claims.Impersonated {
		httputil.Error(w, http.StatusForbidden, "your own settings can't be changed while you are logged in as an organization")
		return
	}
	var req userRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if req.DateFormat != nil && !dateFormats[*req.DateFormat] {
		httputil.BadRequest(w, badDate)
		return
	}
	if req.TimeFormat != nil && !timeFormats[*req.TimeFormat] {
		httputil.BadRequest(w, badTime)
		return
	}
	if req.TimeZone.Value != nil && !validZone(*req.TimeZone.Value) {
		httputil.BadRequest(w, badZone)
		return
	}
	if err := h.queries.UpdateUserDateTimeFormat(r.Context(), db.UpdateUserDateTimeFormatParams{
		UserID:      auth.UserIDFromContext(r.Context()),
		DateFormat:  req.DateFormat,
		TimeFormat:  req.TimeFormat,
		SetTimeZone: req.TimeZone.Set,
		TimeZone:    req.TimeZone.Value,
	}); err != nil {
		logging.Error(r.Context(), err, "saving a person's date and time format failed", "datetimeformat.update_me_failed")
		httputil.ServerError(w, "save", "date and time format")
		return
	}
	h.respond(w, r)
}
