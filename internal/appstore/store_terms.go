package appstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/storeterms"

	"openloc/pkg/storeapi"
)

// StoreTermsVersion is the version of the Store Terms this server last read
// from the Store after a daily report (storeterms.PaperSource); "" when it
// knows none: not connected, or never read.
func (s *Service) StoreTermsVersion(ctx context.Context) (string, error) {
	v, err := s.q.GetStoreTermsVersion(ctx)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("read the Store Terms version: %w", err)
	case v == nil:
		return "", nil
	}
	return *v, nil
}

// RefreshStoreTerms reads the version of the Store Terms the Store serves now
// and keeps it, server-wide; a Store Terms acceptance with no version takes
// it when its tick is not older than the version (SaveStoreTermsVersion).
// It runs after a successful report (the daily one, or a sync), so it
// reaches the Store only when this server is connected. A shared server has
// the version in its papers and reads nothing. A failed read changes
// nothing.
func (s *Service) RefreshStoreTerms(ctx context.Context) error {
	if _, err := s.credentials(ctx); errors.Is(err, errNotConnected) {
		return nil
	} else if err != nil {
		return err
	}
	papers, shared, err := s.HostedPapers(ctx)
	if err != nil {
		return err
	}
	version := ""
	if shared {
		for _, p := range papers {
			if p.ID == storeapi.PaperStoreTerms {
				version = p.Version
			}
		}
	} else {
		t, err := s.client.Terms(ctx)
		if err != nil {
			return err
		}
		version = t.Version
	}
	if version == "" {
		return nil
	}
	var since pgtype.Timestamptz
	if d, ok := storeterms.VersionDate(version); ok {
		since = pgtype.Timestamptz{Time: d, Valid: true}
	}
	if err := s.q.SaveStoreTermsVersion(ctx, db.SaveStoreTermsVersionParams{Version: version, Since: since}); err != nil {
		return fmt.Errorf("save the Store Terms version: %w", err)
	}
	return nil
}

// Terms reads the Store Terms the store serves now; it needs no key.
func (c *Client) Terms(ctx context.Context) (storeapi.Terms, error) {
	var out storeapi.Terms
	data, err := c.get(ctx, storeapi.PathTerms, "", maxResponse)
	if err != nil {
		return out, err
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, fmt.Errorf("the Store %s: %w", storeapi.PathTerms, err)
	}
	if strings.TrimSpace(out.Version) == "" {
		return out, fmt.Errorf("the Store %s: no version", storeapi.PathTerms)
	}
	return out, nil
}
