// Package storeterms holds each organization until it accepted the OpenLoc
// Integration Store Terms. The person who makes an organization (first-run
// setup, sign-up) ticks a box that links to the Store's Terms page; an
// organization made with no one to tick (`server create-org`, an operator,
// a vendor-org invite) is held when its first owner or admin signs in, who
// ticks then. The record (who and when) stays on this server; no Store
// connection is needed. On a server we host and share, one tick takes the
// Store Terms with the hosted papers (papers.go).
package storeterms

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// termsPath is the Store's page of its Terms, under the Store's origin.
const termsPath = "/terms"

// TermsURL is the Store Terms page of the Store at storeURL.
func TermsURL(storeURL string) string {
	return strings.TrimSuffix(storeURL, "/") + termsPath
}

// TermsName is the paper's name, as the tick says it.
const TermsName = "OpenLoc Integration Store Terms"

// Service answers whether an organization must still accept, and records
// its yes.
type Service struct {
	q    db.Querier
	pool database.TxBeginner
	// hold: an organization without an acceptance is held at sign-in. Off
	// only in tests that make organizations without the tick.
	hold bool
	// papers gives the hosted papers of a shared server; nil: none.
	papers PaperSource
	// termsURL is the Store's Terms page (SetTermsURL).
	termsURL string
	// clear holds the organizations the sign-in gate lets in for good: they
	// accepted, or never accept, and no papers can come.
	clear sync.Map
}

// SetPapers makes a shared server ask for the hosted papers.
func (s *Service) SetPapers(p PaperSource) { s.papers = p }

// SetTermsURL names the Store's Terms page, which the tick links to.
func (s *Service) SetTermsURL(url string) { s.termsURL = url }

// Paper is the Store Terms as the one paper an organization ticks on a
// server that lists no hosted papers, with the version the server knows ("":
// none; a failed read knows none).
func (s *Service) Paper(ctx context.Context) storeapi.Paper {
	v, err := s.storeTermsVersion(ctx)
	if err != nil {
		logging.Warn(ctx, err, "Store Terms version not read", "store-terms-version-read-failed")
	}
	return s.termsPaper(v)
}

func (s *Service) termsPaper(version string) storeapi.Paper {
	return storeapi.Paper{ID: storeapi.PaperStoreTerms, Name: TermsName, URL: s.termsURL, Version: version, Accept: true}
}

// New returns the service. hold turns the sign-in hold on.
func New(q db.Querier, pool database.TxBeginner, hold bool) *Service {
	return &Service{q: q, pool: pool, hold: hold}
}

// Status is what an organization sees of the step.
type Status struct {
	// Papers: on a shared server, the papers the organization must still
	// tick (one tick takes all, the Store Terms too); else empty.
	Papers []storeapi.Paper `json:"papers"`
	// Accepted: the organization accepted the Store Terms.
	Accepted bool `json:"accepted"`
	// AcceptedAt is when.
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
	// SignInRequired: until an owner or admin accepts, nobody of it gets
	// in: it has not accepted the Store Terms, or Papers is not empty.
	SignInRequired bool `json:"sign_in_required"`
	// TrialWaiting: staff gave the organization a trial in the Store that
	// has not started; an owner or admin starts it once the
	// organization accepted.
	TrialWaiting bool `json:"trial_waiting"`
	// Changed: the papers the organization accepted whose newer version it
	// has not accepted yet, for owners and admins only; it blocks nothing.
	Changed []storeapi.Paper `json:"changed"`
}

// Status returns tenantID's state.
func (s *Service) Status(ctx context.Context, tenantID int64) (Status, error) {
	row, err := s.q.GetStoreTermsState(ctx, tenantID)
	if err != nil {
		return Status{}, fmt.Errorf("read Store Terms state: %w", err)
	}
	due, err := s.papersDue(ctx, row)
	if err != nil {
		return Status{}, err
	}
	out := Status{Papers: []storeapi.Paper{}, Changed: []storeapi.Paper{}, Accepted: row.Accepted, TrialWaiting: row.TrialWaiting}
	if due != nil {
		out.Papers = due
	}
	if row.Accepted {
		at := row.AcceptedAt.Time
		out.AcceptedAt = &at
	}
	out.SignInRequired = len(due) > 0 || s.termsHeld(row)
	if !out.SignInRequired {
		changed, err := s.changed(ctx, row)
		if err != nil {
			return Status{}, err
		}
		out.Changed = changed
	}
	return out, nil
}

// termsHeld: the organization waits at sign-in for the Store Terms.
func (s *Service) termsHeld(row db.GetStoreTermsStateRow) bool {
	return s.hold && !row.Accepted && !row.Demo
}

// Accept records tenantID's yes, given by userID, with the version the
// server knows. The first record is kept.
func (s *Service) Accept(ctx context.Context, tenantID, userID int64) error {
	v, err := s.storeTermsVersion(ctx)
	if err != nil {
		return err
	}
	return auth.RecordStoreTerms(ctx, s.q, tenantID, userID, v)
}

// Blocked reports whether tenantID is held at sign-in, and whether for the
// hosted papers: nobody has accepted the Store Terms yet, or it must tick
// the papers of a shared server.
func (s *Service) Blocked(ctx context.Context, tenantID int64) (blocked, papers bool, err error) {
	if !s.hold && s.papers == nil {
		return false, false, nil
	}
	if _, ok := s.clear.Load(tenantID); ok {
		return false, false, nil
	}
	row, err := s.q.GetStoreTermsState(ctx, tenantID)
	if err != nil {
		return false, false, fmt.Errorf("read Store Terms state: %w", err)
	}
	due, err := s.papersDue(ctx, row)
	if err != nil {
		return false, false, err
	}
	if len(due) > 0 {
		return true, true, nil
	}
	if s.termsHeld(row) {
		return true, false, nil
	}
	// Only an answer that cannot change back: a plan may change, a shared
	// server may still wait for its list, and staff may mark a server we
	// host shared.
	neverShared := s.papers == nil || !s.papers.MayShare()
	if neverShared || row.PapersAccepted || !row.Customer {
		s.clear.Store(tenantID, struct{}{})
	}
	return false, false, nil
}
