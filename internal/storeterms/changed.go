package storeterms

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/pkg/storeapi"
)

// When the Store changes a paper an organization accepted, its owners and
// admins see a banner until one of them accepts the new version. Nothing is
// held for it. The server knows the current versions from the Store: a
// shared server from its list of papers, any other connected server from the
// Store Terms it reads after its daily report. A server that knows no
// version shows nothing.

// storeTermsVersion is the version of the Store Terms the server knows; ""
// when none.
func (s *Service) storeTermsVersion(ctx context.Context) (string, error) {
	if s.papers == nil {
		return "", nil
	}
	list, shared, err := s.papers.HostedPapers(ctx)
	if err != nil {
		return "", err
	}
	if shared {
		for _, p := range list {
			if p.ID == storeapi.PaperStoreTerms {
				return p.Version, nil
			}
		}
		return "", nil
	}
	return s.papers.StoreTermsVersion(ctx)
}

// currentPapers are the papers the organization must accept, at the versions
// the server knows: on a shared server every paper of the list it accepts
// (a vendor organization only the Store Terms), else the Store Terms. Empty
// when the server knows no version, and for the demo organization.
func (s *Service) currentPapers(ctx context.Context, row db.GetStoreTermsStateRow) ([]storeapi.Paper, error) {
	if s.papers == nil || row.Demo {
		return nil, nil
	}
	list, shared, err := s.papers.HostedPapers(ctx)
	if err != nil {
		return nil, err
	}
	var out []storeapi.Paper
	if shared {
		for _, p := range list {
			if p.Accept && (row.Customer || p.ID == storeapi.PaperStoreTerms) {
				out = append(out, p)
			}
		}
		return out, nil
	}
	v, err := s.papers.StoreTermsVersion(ctx)
	if err != nil || v == "" {
		return nil, err
	}
	return []storeapi.Paper{s.termsPaper(v)}, nil
}

// acceptedVersions is the version of each paper the organization accepted.
func acceptedVersions(row db.GetStoreTermsStateRow) (map[string]string, error) {
	out := map[string]string{}
	if row.HostedPapers != nil {
		var kept []paperVersion
		if err := json.Unmarshal(row.HostedPapers, &kept); err != nil {
			return nil, fmt.Errorf("read the hosted papers: %w", err)
		}
		for _, p := range kept {
			out[p.ID] = p.Version
		}
	}
	if _, ok := out[storeapi.PaperStoreTerms]; !ok && row.TermsVersion != nil {
		out[storeapi.PaperStoreTerms] = *row.TermsVersion
	}
	return out, nil
}

// VersionDate is the day a version of a paper is in force from: the Store
// names its versions by that day (YYYY-MM-DD). false for a version with no
// such date.
func VersionDate(version string) (time.Time, bool) {
	d, err := time.Parse(time.DateOnly, version)
	return d, err == nil
}

// changed are the current papers whose version the organization has not
// accepted. A Store Terms record with no version counts as that version when
// its tick is not older than the version (SaveStoreTermsVersion gives it the
// version at the next read); an older tick lists it.
func (s *Service) changed(ctx context.Context, row db.GetStoreTermsStateRow) ([]storeapi.Paper, error) {
	out := []storeapi.Paper{}
	if !row.Accepted && !row.PapersAccepted {
		return out, nil
	}
	current, err := s.currentPapers(ctx, row)
	if err != nil || len(current) == 0 {
		return out, err
	}
	have, err := acceptedVersions(row)
	if err != nil {
		return nil, err
	}
	for _, p := range current {
		v, ok := have[p.ID]
		switch {
		case ok && v != "" && v != p.Version:
			out = append(out, p)
		case !ok && p.ID != storeapi.PaperStoreTerms:
			out = append(out, p)
		case !ok && olderTick(row, p.Version):
			out = append(out, p)
		}
	}
	return out, nil
}

// olderTick: the organization's Store Terms tick, saved with no version, is
// older than the day version is in force from.
func olderTick(row db.GetStoreTermsStateRow, version string) bool {
	d, ok := VersionDate(version)
	return ok && row.Accepted && row.AcceptedAt.Time.Before(d)
}

// Renew records tenantID's yes, by userID, to the newer versions of shown,
// which must be the changed papers as the banner showed them. The record of
// each paper is replaced: who, when and the version.
func (s *Service) Renew(ctx context.Context, tenantID, userID int64, shown []storeapi.AcceptedPaper) error {
	return database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		row, err := q.GetStoreTermsState(ctx, tenantID)
		if err != nil {
			return fmt.Errorf("read Store Terms state: %w", err)
		}
		changed, err := s.changed(ctx, row)
		if err != nil {
			return err
		}
		switch {
		case len(changed) == 0:
			return nil
		case len(shown) == 0:
			return ErrPapersRequired
		case !samePapers(changed, shown):
			return ErrPapersChanged
		}
		uid := &userID
		if userID == 0 {
			uid = nil
		}
		for _, p := range changed {
			if p.ID == storeapi.PaperStoreTerms {
				if err := q.RenewStoreTerms(ctx, db.RenewStoreTermsParams{TenantID: tenantID, UserID: uid, TermsVersion: p.Version}); err != nil {
					return fmt.Errorf("renew Store Terms: %w", err)
				}
			}
		}
		if row.HostedPapers == nil {
			return nil
		}
		return renewHostedPapers(ctx, q, tenantID, uid, row.HostedPapers, changed)
	})
}

// renewHostedPapers writes the changed papers' versions into the hosted
// papers tick, keeping the others.
func renewHostedPapers(ctx context.Context, q db.Querier, tenantID int64, uid *int64, raw []byte, changed []storeapi.Paper) error {
	var kept []paperVersion
	if err := json.Unmarshal(raw, &kept); err != nil {
		return fmt.Errorf("read the hosted papers: %w", err)
	}
	for _, p := range changed {
		found := false
		for i := range kept {
			if kept[i].ID == p.ID {
				kept[i].Version, found = p.Version, true
			}
		}
		if !found {
			kept = append(kept, paperVersion{p.ID, p.Version})
		}
	}
	out, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	org, err := q.GetPapersOrganization(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("read the organization of the tick: %w", err)
	}
	if err := q.RenewHostedPapers(ctx, db.RenewHostedPapersParams{TenantID: org, UserID: uid, Papers: out}); err != nil {
		return fmt.Errorf("renew the hosted papers: %w", err)
	}
	return nil
}
