// Package storeterms asks each organization once to accept the OpenLoc
// Integration Store Terms the image ships: at its first key for a
// pre-installed integration, at its first install from the Store, or, for an
// organization that existed before the step, when its first owner or admin
// signs in. The record stays on this server; no Store connection is needed.
// On a server we host and share, one tick takes the Store Terms with the
// hosted papers (papers.go).
package storeterms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/pkg/storeapi"
)

// Load reads the Store Terms the image ships: the file the lock's
// store-terms line names, in dir (EXTENSION_PREINSTALLED_DIR). nil when the
// lock names no terms, which turns the step off. A named file that is
// missing, differs from the lock's SHA-256 or carries another version is an
// error: the server must not show a text the image did not pin.
func Load(dir string) (*storeapi.Terms, error) {
	lock, err := extension.ReadLockFile(dir)
	if err != nil {
		return nil, err
	}
	if lock.Terms == nil {
		return nil, nil
	}
	path := filepath.Join(dir, lock.Terms.FileName())
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("the Store Terms %s pins: %w", extension.LockFile, err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != lock.Terms.SHA256 {
		return nil, fmt.Errorf("%s: SHA-256 %s, %s pins %s", path, got, extension.LockFile, lock.Terms.SHA256)
	}
	t, err := extension.DecodeTerms(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if t.Version != lock.Terms.Version {
		return nil, fmt.Errorf("%s: carries version %q, %s pins %q", path, t.Version, extension.LockFile, lock.Terms.Version)
	}
	return &t, nil
}

// Service answers whether an organization must still accept, and records
// its yes.
type Service struct {
	q     db.Querier
	pool  database.TxBeginner
	terms *storeapi.Terms // nil: the image ships none, the step is off
	// papers gives the hosted papers of a shared server; nil: none.
	papers PaperSource
	// clear holds the organizations the sign-in gate lets in for good: they
	// accepted, or they were made after the step, and no papers can come.
	clear sync.Map
}

// SetPapers makes a shared server ask for the hosted papers.
func (s *Service) SetPapers(p PaperSource) { s.papers = p }

// New returns the service. terms is Load's answer.
func New(q db.Querier, pool database.TxBeginner, terms *storeapi.Terms) *Service {
	return &Service{q: q, pool: pool, terms: terms}
}

// Shipped reports whether the image ships Store Terms.
func (s *Service) Shipped() bool { return s.terms != nil }

// Status is what an organization sees of the step.
type Status struct {
	// Shipped: the image ships Store Terms. Without them there is no step.
	Shipped bool `json:"shipped"`
	// Papers: on a shared server, the papers the organization must still
	// tick (one tick takes all, the Store Terms too); else empty.
	Papers []storeapi.Paper `json:"papers"`
	// Accepted: the organization accepted them.
	Accepted bool `json:"accepted"`
	// SignInRequired: until an owner or admin accepts, nobody of it gets
	// in: it existed before the Store Terms step and has not accepted, or
	// Papers is not empty.
	SignInRequired bool `json:"sign_in_required"`
	// TrialWaiting: staff gave the organization a trial in the Store that
	// has not started; an owner or admin starts it on "Your trial", once
	// the organization accepted.
	TrialWaiting bool `json:"trial_waiting"`
	// Version and Markdown are the shipped terms.
	Version  string `json:"version,omitempty"`
	Markdown string `json:"markdown,omitempty"`
	// AcceptedVersion and AcceptedAt are the organization's record.
	AcceptedVersion string     `json:"accepted_version,omitempty"`
	AcceptedAt      *time.Time `json:"accepted_at,omitempty"`
	// Preinstalled names the providers whose first key asks for the terms;
	// empty once accepted.
	Preinstalled []string `json:"preinstalled"`
}

// Status returns tenantID's state.
func (s *Service) Status(ctx context.Context, tenantID int64) (Status, error) {
	out := Status{Preinstalled: []string{}, Papers: []storeapi.Paper{}}
	if s.terms == nil && s.papers == nil {
		return out, nil
	}
	row, err := s.q.GetStoreTermsState(ctx, tenantID)
	if err != nil {
		return Status{}, fmt.Errorf("read Store Terms state: %w", err)
	}
	due, err := s.papersDue(ctx, row)
	if err != nil {
		return Status{}, err
	}
	if due != nil {
		out.Papers = due
	}
	out.TrialWaiting = row.TrialWaiting
	out.SignInRequired = len(due) > 0 || s.termsHeld(row)
	if s.terms == nil {
		return out, nil
	}
	out.Shipped, out.Version, out.Markdown = true, s.terms.Version, s.terms.Markdown
	if accepted(row) {
		out.Accepted, out.AcceptedVersion = true, *row.TermsVersion
		at := row.AcceptedAt.Time
		out.AcceptedAt = &at
		return out, nil
	}
	list, err := s.q.ListServerExtensions(ctx)
	if err != nil {
		return Status{}, fmt.Errorf("list pre-installed integrations: %w", err)
	}
	for _, e := range list {
		out.Preinstalled = append(out.Preinstalled, e.ExtID)
	}
	return out, nil
}

// termsHeld: the organization waits at sign-in for the Store Terms.
func (s *Service) termsHeld(row db.GetStoreTermsStateRow) bool {
	return s.terms != nil && row.SigninRequired && !accepted(row)
}

// Accept records tenantID's yes, given by userID. The first record is kept.
func (s *Service) Accept(ctx context.Context, tenantID, userID int64) error {
	return s.accept(ctx, s.q, tenantID, userID)
}

func (s *Service) accept(ctx context.Context, q db.Querier, tenantID, userID int64) error {
	if s.terms == nil {
		return ErrNotShipped
	}
	uid := &userID
	if userID == 0 {
		uid = nil
	}
	if err := q.AcceptStoreTerms(ctx, db.AcceptStoreTermsParams{TenantID: tenantID, UserID: uid, TermsVersion: s.terms.Version}); err != nil {
		return fmt.Errorf("record Store Terms: %w", err)
	}
	return nil
}

// Save runs save on q. With accept it records the yes and runs save in one
// transaction instead: neither is kept without the other. A nil Service
// only runs save.
func (s *Service) Save(ctx context.Context, q db.Querier, accept bool, tenantID, userID int64, save func(q db.Querier) error) error {
	if !accept || s == nil {
		return save(q)
	}
	return database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		if err := s.accept(ctx, q, tenantID, userID); err != nil {
			return err
		}
		return save(q)
	})
}

// ErrNotShipped means the image ships no Store Terms.
var ErrNotShipped = errors.New("this server ships no Store Terms")

// Pending reports whether tenantID must still accept before its first key
// for a pre-installed integration or its first install from the Store.
func (s *Service) Pending(ctx context.Context, tenantID int64) (bool, error) {
	if s.terms == nil {
		return false, nil
	}
	row, err := s.q.GetStoreTermsState(ctx, tenantID)
	if err != nil {
		return false, fmt.Errorf("read Store Terms state: %w", err)
	}
	return !accepted(row), nil
}

// accepted reports whether the organization accepted the Store Terms.
func accepted(row db.GetStoreTermsStateRow) bool {
	return row.TermsVersion != nil
}

// KeyNeedsTerms reports whether a key for provider in tenantID must come
// with the yes: the terms ship, provider is a pre-installed integration,
// and the organization has not accepted.
func (s *Service) KeyNeedsTerms(ctx context.Context, tenantID int64, provider string) (bool, error) {
	if s.terms == nil {
		return false, nil
	}
	if _, err := s.q.GetServerExtension(ctx, provider); errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("look up pre-installed integration: %w", err)
	}
	return s.Pending(ctx, tenantID)
}

// Blocked reports whether tenantID is held at sign-in, and whether for the
// hosted papers: it existed before the Store Terms step and nobody has
// accepted yet, or it must tick the papers of a shared server.
func (s *Service) Blocked(ctx context.Context, tenantID int64) (blocked, papers bool, err error) {
	if s.terms == nil && s.papers == nil {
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
	termsDone := s.terms == nil || accepted(row) || !row.SigninRequired
	neverShared := s.papers == nil || !s.papers.MayShare()
	if termsDone && (neverShared || row.PapersAccepted || !row.Customer) {
		s.clear.Store(tenantID, struct{}{})
	}
	return false, false, nil
}
