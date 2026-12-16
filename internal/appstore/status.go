package appstore

import (
	"context"
	"time"

	"openloc/pkg/storeapi"
)

// Status is what the Store page and its warning bar show. It
// never carries the secret.
type Status struct {
	Connected bool `json:"connected"`
	// Managed: a server we host, by its deployment or by the Store's
	// hosted plan; it is not disconnected here.
	Managed      bool       `json:"managed"`
	StoreURL     string     `json:"store_url"`
	Plan         string     `json:"plan,omitempty"`
	Company      string     `json:"company,omitempty"`
	AdminEmail   string     `json:"admin_email,omitempty"`
	ConnectedAt  *time.Time `json:"connected_at,omitempty"`
	KeyExpiresAt *time.Time `json:"key_expires_at,omitempty"`
	LastReportAt *time.Time `json:"last_report_at,omitempty"`
	LastError    string     `json:"last_error,omitempty"`
	// State is the effective state: a storeapi State, StateKeyRanOut, or any
	// other text the store sends. Empty when the server is not connected.
	State         string     `json:"state,omitempty"`
	Reason        string     `json:"reason,omitempty"`
	Since         *time.Time `json:"since,omitempty"`
	LicenseEndsAt *time.Time `json:"license_ends_at,omitempty"`
	AccessEndsAt  *time.Time `json:"access_ends_at,omitempty"`
	// Line is one sentence that says the state.
	Line   string `json:"line"`
	Notice string `json:"notice"`
	// Warn: the state needs the platform admin's eye; the app shows a bar.
	Warn bool `json:"warn"`
	// Shared: the Store shares this server, so it always counts feature use.
	Shared bool `json:"shared"`
}

// Status returns the connection and its state. It reads two rows, so the
// warning bar can ask for it on every page.
func (s *Service) Status(ctx context.Context) (Status, error) {
	now := time.Now()
	st := Status{StoreURL: s.cfg.StoreURL, Notice: LicenseNotice}
	a, err := s.access(ctx, now)
	if err != nil {
		return st, err
	}
	st.Managed, st.Shared = s.isHosted(a), s.isShared(a)
	// A server the store no longer knows shows as not connected; the page
	// offers Connect again unless the server is hosted. The key's end shows
	// only while it is usable.
	if c := a.conn; c != nil && a.state != StateUnknownInstance {
		st.Connected = true
		st.Plan, st.Company, st.AdminEmail = c.Plan, c.Company, c.AdminEmail
		st.ConnectedAt = timePtr(c.ConnectedAt.Time, c.ConnectedAt.Valid)
		if a.usableKey() {
			st.KeyExpiresAt = timePtr(c.KeyExpiresAt.Time, c.KeyExpiresAt.Valid)
		}
		st.LastReportAt = timePtr(c.LastReportAt.Time, c.LastReportAt.Valid)
		if c.LastError != nil {
			st.LastError = *c.LastError
		}
	}
	st.State, st.Line, st.Warn = a.state, a.line(now), a.warn()
	if st.Connected && st.Plan == storeapi.PlanHosted && !st.Managed {
		st.Line, st.Warn = st.Line+" "+msgMarkIgnored, true
	}
	if l := a.latest; l != nil {
		st.Reason, st.Since, st.LicenseEndsAt, st.AccessEndsAt = l.Reason, l.Since, l.LicenseEndsAt, l.AccessEndsAt
	}
	return st, nil
}

// Connected reports whether this server may use the Store now: a hosted
// server may until the store ends its access; any other one needs a saved
// connection the store has not refused, expired, revoked or forgotten. A nil Service has
// none.
func (s *Service) Connected(ctx context.Context) (bool, error) {
	if s == nil {
		return false, nil
	}
	a, err := s.access(ctx, time.Now())
	if err != nil {
		return false, err
	}
	switch {
	case a.state == storeapi.StateExpired || a.state == storeapi.StateRevoked || a.state == StateUnknownInstance:
		return false, nil
	case a.conn == nil:
		return s.cfg.Hosted != nil, nil
	}
	return a.conn.LastError == nil, nil
}

func timePtr(t time.Time, ok bool) *time.Time {
	if !ok {
		return nil
	}
	return &t
}
