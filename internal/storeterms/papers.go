package storeterms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/pkg/storeapi"
)

// On a server we host and share, one tick accepts the papers the Store
// lists (storeapi.Paper): the Store Terms, the Hosted Terms and the Data
// Processing Agreement, and says the person read the two privacy papers.

// PaperSource gives the papers of a shared server. shared is false on any
// other server; a shared server may have no list yet. MayShare is false on
// a server the Store can never share, one we do not host.
// StoreTermsVersion is the version of the Store Terms a connected server
// last read from the Store; "" when it knows none.
type PaperSource interface {
	HostedPapers(ctx context.Context) (papers []storeapi.Paper, shared bool, err error)
	MayShare() bool
	StoreTermsVersion(ctx context.Context) (string, error)
}

// PapersError refuses a tick; it carries its own status and code.
type PapersError struct {
	Status        int
	Code, Message string
}

func (e *PapersError) Error() string     { return e.Message }
func (e *PapersError) StatusCode() int   { return e.Status }
func (e *PapersError) ErrorCode() string { return e.Code }

var (
	// ErrPapersRequired: the request lacks the tick, or a trial starts
	// before the organization accepted.
	ErrPapersRequired = &PapersError{http.StatusBadRequest, "papers_required", "Accept the terms first."}
	// ErrPapersChanged: the page showed another list than the server's.
	ErrPapersChanged = &PapersError{http.StatusConflict, "papers_changed", "The terms changed. Read them again and tick the box."}
	// ErrPapersNotLoaded: a shared server that has no list from the Store yet.
	ErrPapersNotLoaded = &PapersError{http.StatusServiceUnavailable, "papers_not_loaded", "Try again in a minute."}
)

// paperVersion is one paper of a tick, as hosted_papers_acceptances keeps it.
type paperVersion struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

// AcceptPapers checks that shown names every paper of list with its
// version, then records the tick of tenantID by userID on q: the papers,
// and, when the list has the Store Terms, the organization's Store Terms
// record, as every other yes writes it. A
// tick in a test organization counts for its organization. The first tick
// is kept. It returns the tick as the Store keeps it. Run it in a
// transaction.
func AcceptPapers(ctx context.Context, q db.Querier, tenantID, userID int64, list []storeapi.Paper, shown []storeapi.AcceptedPaper) ([]storeapi.AcceptedPaper, error) {
	if len(list) == 0 {
		return nil, ErrPapersNotLoaded
	}
	if len(shown) == 0 {
		return nil, ErrPapersRequired
	}
	if !samePapers(list, shown) {
		return nil, ErrPapersChanged
	}
	kept := make([]paperVersion, len(list))
	terms, termsVersion := false, ""
	for i, p := range list {
		kept[i] = paperVersion{p.ID, p.Version}
		if p.ID == storeapi.PaperStoreTerms {
			terms, termsVersion = true, p.Version
		}
	}
	raw, err := json.Marshal(kept)
	if err != nil {
		return nil, err
	}
	uid := &userID
	if userID == 0 {
		uid = nil
	}
	tenantID, err = q.GetPapersOrganization(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("read the organization of the tick: %w", err)
	}
	if err := q.AcceptHostedPapers(ctx, db.AcceptHostedPapersParams{TenantID: tenantID, UserID: uid, Papers: raw}); err != nil {
		return nil, fmt.Errorf("record the hosted papers: %w", err)
	}
	if terms {
		if err := auth.RecordStoreTerms(ctx, q, tenantID, userID, termsVersion); err != nil {
			return nil, err
		}
	}
	row, err := q.GetHostedPapers(ctx, tenantID)
	if err != nil {
		return nil, fmt.Errorf("read the hosted papers: %w", err)
	}
	return AcceptedPapers(row.Papers, row.AcceptedAt.Time)
}

// AcceptedPapers turns a saved tick into what the Store keeps.
func AcceptedPapers(raw []byte, at time.Time) ([]storeapi.AcceptedPaper, error) {
	var kept []paperVersion
	if err := json.Unmarshal(raw, &kept); err != nil {
		return nil, fmt.Errorf("read the hosted papers: %w", err)
	}
	out := make([]storeapi.AcceptedPaper, len(kept))
	for i, p := range kept {
		out[i] = storeapi.AcceptedPaper{ID: p.ID, Version: p.Version, AcceptedAt: at}
	}
	return out, nil
}

// samePapers: shown names exactly the papers of list, with their versions.
func samePapers(list []storeapi.Paper, shown []storeapi.AcceptedPaper) bool {
	if len(list) != len(shown) {
		return false
	}
	want := make(map[string]string, len(list))
	for _, p := range list {
		want[p.ID] = p.Version
	}
	for _, p := range shown {
		if v, ok := want[p.ID]; !ok || v != p.Version {
			return false
		}
		delete(want, p.ID)
	}
	return true
}

// papersDue is the list tenantID must still tick, nil when none: on a
// shared server with a list, a customer organization that did not tick.
func (s *Service) papersDue(ctx context.Context, row db.GetStoreTermsStateRow) ([]storeapi.Paper, error) {
	if s.papers == nil || !row.Customer || row.PapersAccepted {
		return nil, nil
	}
	list, shared, err := s.papers.HostedPapers(ctx)
	if err != nil || !shared {
		return nil, err
	}
	return list, nil
}
