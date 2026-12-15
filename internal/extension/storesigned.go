package extension

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// zipReadTimeout bounds one zip's download, so a stalled read fails that
// row and the pass goes on.
var zipReadTimeout = time.Minute

// MarkStoreSigned decides the Store mark of each live integration whose mark
// was not decided for the zip it holds, once, from that zip's signature:
// true for the Store's, at any trust level, without the pre-installed mark.
// Install decides the mark, so only rows saved without it are read. A zip
// that cannot be downloaded stays undecided for the next pass; the error
// says how many. It returns how many rows it marked as from the Store.
func (s *Service) MarkStoreSigned(ctx context.Context) (int, error) {
	rows, err := s.q.ListExtensionsToMarkStoreSigned(ctx)
	if err != nil {
		return 0, fmt.Errorf("list integrations without a known Store mark: %w", err)
	}
	marked := 0
	var errs []error
	for _, r := range rows {
		rctx, cancel := context.WithTimeout(ctx, zipReadTimeout)
		data, err := s.readZip(rctx, r.StorageKey)
		cancel()
		if err != nil {
			errs = append(errs, fmt.Errorf("integration %s: %w", r.ExtID, err))
			continue
		}
		store := false
		if pkg, err := ReadPackage(data); err == nil && pkg.SHA256 == r.Sha256 {
			trust, err := pkg.Trust(s.trusted)
			store = err == nil && trust.Marketplace && !trust.Preinstalled
		}
		if err := s.q.MarkExtensionStoreSigned(ctx, db.MarkExtensionStoreSignedParams{
			ID: r.ID, Sha256: r.Sha256, StoreSigned: store,
		}); err != nil {
			errs = append(errs, fmt.Errorf("mark integration %s: %w", r.ExtID, err))
			continue
		}
		if store {
			marked++
			logging.Info(ctx, "Integration marked as from the Store", "extension-store-marked",
				logging.Label("extension_id", r.ExtID))
		}
	}
	if len(errs) > 0 {
		return marked, fmt.Errorf("%d of %d integrations left without a Store mark: %w", len(errs), len(rows), errors.Join(errs...))
	}
	return marked, nil
}
