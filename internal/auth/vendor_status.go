package auth

import (
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// The statuses of a vendor org (set by its client) and of a vendor org's
// member (set by the vendor's admins). Testing and Active take new work; On
// hold keeps access and the tasks it has but takes no new work, and may end
// in Disabled at a set time; Disabled and Archived end access
// (vendor_disabled_at, memberships.disabled_at).
const (
	VendorStatusTesting  = "testing"
	VendorStatusActive   = "active"
	VendorStatusOnHold   = "on_hold"
	VendorStatusDisabled = "disabled"
	VendorStatusArchived = "archived"
)

// Membership disabled_reason values an admin sets by hand: DisabledOffboarded
// (Disabled) and, in a vendor org, DisabledArchived (the relationship ended
// normally). Only the org itself enables either again.
const (
	DisabledOffboarded = "offboarded"
	DisabledArchived   = "archived"
)

// VendorStatusNoteMax is the longest note a status takes, in characters.
const VendorStatusNoteMax = 500

// VendorStatus is how a vendor org or a vendor's member is shown: one of the
// VendorStatus* values, when an On hold ends in Disabled (null: never by
// itself), and a note.
type VendorStatus struct {
	Status      string             `json:"status"`
	OnHoldUntil pgtype.Timestamptz `json:"on_hold_until"`
	Note        *string            `json:"note"`
}

// ShownStatus is a vendor org's or a vendor member's status from its columns:
// the access switch when it is off (Archived when archived, otherwise
// Disabled, whether by hand, for disuse or after an email change), else the
// work status.
func ShownStatus(disabledAt pgtype.Timestamptz, archived bool, workStatus string, until pgtype.Timestamptz, note *string) VendorStatus {
	if disabledAt.Valid {
		s := VendorStatusDisabled
		if archived {
			s = VendorStatusArchived
		}
		return VendorStatus{Status: s, Note: note}
	}
	return VendorStatus{Status: workStatus, OnHoldUntil: until, Note: note}
}

// IsArchived reports whether a vendor org's disabled kind or a membership's
// disabled reason is Archived (both store "archived").
func IsArchived(kindOrReason *string) bool {
	return kindOrReason != nil && *kindOrReason == VendorStatusArchived
}

// VendorTakesWork reports whether a vendor org may get new work: approved,
// not turned off by its client and not on hold.
func VendorTakesWork(t db.Tenant) bool {
	return t.Kind == TenantKindVendor && t.Status == "approved" && !t.VendorDisabledAt.Valid &&
		t.VendorWorkStatus != VendorStatusOnHold
}

// StatusChange asks to set a vendor org's or a vendor member's status, with
// an optional note. OnHoldUntil (RFC 3339, in the future), for On hold only,
// is when the hold ends in Disabled; without it the hold lasts until someone
// changes the status. On hold keeps the tasks the vendor or member has.
type StatusChange struct {
	Status      string  `json:"status"`
	Note        *string `json:"note"`
	OnHoldUntil *string `json:"on_hold_until"`
}

// ValidStatusChange is a checked StatusChange.
type ValidStatusChange struct {
	Status      string
	Note        *string
	OnHoldUntil pgtype.Timestamptz
}

// EndsAccess reports whether the status turns access off.
func (c ValidStatusChange) EndsAccess() bool {
	return c.Status == VendorStatusDisabled || c.Status == VendorStatusArchived
}

// Validate checks c against now. A refusal is a ClientError.
func (c StatusChange) Validate(now time.Time) (ValidStatusChange, error) {
	out := ValidStatusChange{Status: c.Status}
	switch c.Status {
	case VendorStatusTesting, VendorStatusActive, VendorStatusOnHold, VendorStatusDisabled, VendorStatusArchived:
	default:
		return out, httputil.NewClientError("status must be testing, active, on_hold, disabled or archived")
	}
	if c.Note != nil {
		note := strings.TrimSpace(*c.Note)
		if len([]rune(note)) > VendorStatusNoteMax {
			return out, httputil.NewClientError("note must be at most 500 characters")
		}
		if strings.IndexFunc(note, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) >= 0 {
			return out, httputil.NewClientError("note must not contain control characters")
		}
		if note != "" {
			out.Note = &note
		}
	}
	if c.OnHoldUntil != nil && *c.OnHoldUntil != "" {
		if c.Status != VendorStatusOnHold {
			return out, httputil.NewClientError("on_hold_until is only for on_hold")
		}
		at, err := time.Parse(time.RFC3339, *c.OnHoldUntil)
		if err != nil {
			return out, httputil.NewClientError("on_hold_until must be a date and time (RFC 3339)")
		}
		if !at.After(now) {
			return out, httputil.NewClientError("on_hold_until must be in the future")
		}
		out.OnHoldUntil = pgtype.Timestamptz{Time: at, Valid: true}
	}
	return out, nil
}
