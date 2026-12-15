package extension

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/pkg/extsign"
)

// DefaultAllowedTiers applies to an organization without a policy row:
// every trust level.
var DefaultAllowedTiers = []string{extsign.TierVerified, extsign.TierSideloaded}

// WithTrustedKeys sets the marketplace keys whose counter-signatures give a
// trust level. Without any, every zip installs as sideloaded. Returns s for
// chaining.
func (s *Service) WithTrustedKeys(keys map[string]ed25519.PublicKey) *Service {
	s.trusted = keys
	return s
}

// AllowedTiers returns the trust levels the tenant may install.
func (s *Service) AllowedTiers(ctx context.Context, tenantID int64) ([]string, error) {
	tiers, err := s.q.GetExtensionPolicy(ctx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return slices.Clone(DefaultAllowedTiers), nil
	}
	if err != nil {
		return nil, fmt.Errorf("get integration policy: %w", err)
	}
	return canonicalTiers(tiers), nil
}

// TierOf is the trust level of a stored extensions.tier value or a store
// listing's tier: verified, anything else sideloaded.
func TierOf(t string) string {
	if t == extsign.TierVerified {
		return extsign.TierVerified
	}
	return extsign.TierSideloaded
}

// canonicalTiers keeps the trust levels in tiers, in canonical order.
func canonicalTiers(tiers []string) []string {
	out := make([]string, 0, len(extsign.Tiers))
	for _, t := range extsign.Tiers {
		if slices.Contains(tiers, t) {
			out = append(out, t)
		}
	}
	return out
}

// InvalidPolicyError is a policy the client must fix. Its message is safe to
// show.
type InvalidPolicyError struct{ Msg string }

func (e *InvalidPolicyError) Error() string { return e.Msg }

// SetAllowedTiers replaces the tenant's policy. The list may be empty: then
// nothing new can be installed. It is stored in the canonical tier order.
func (s *Service) SetAllowedTiers(ctx context.Context, tenantID int64, userID *int64, tiers []string) ([]string, error) {
	for _, t := range tiers {
		if !slices.Contains(extsign.Tiers, t) {
			return nil, &InvalidPolicyError{Msg: fmt.Sprintf("unknown trust level %q; the levels are %s",
				t, strings.Join(extsign.Tiers, " and "))}
		}
	}
	out, err := s.q.UpsertExtensionPolicy(ctx, db.UpsertExtensionPolicyParams{
		TenantID: tenantID, AllowedTiers: canonicalTiers(tiers), UpdatedBy: userID,
	})
	if err != nil {
		return nil, fmt.Errorf("save integration policy: %w", err)
	}
	return out, nil
}

// trust checks a package's signature and the tenant's policy. Failures the
// admin must fix are *InvalidPackageError.
func (s *Service) trust(ctx context.Context, tenantID int64, pkg Package) (extsign.Result, error) {
	res, err := pkg.Trust(s.trusted)
	if err != nil {
		return res, &InvalidPackageError{Msg: err.Error()}
	}
	allowed, err := s.AllowedTiers(ctx, tenantID)
	if err != nil {
		return res, err
	}
	if !slices.Contains(allowed, res.Tier) {
		return res, &InvalidPackageError{Msg: fmt.Sprintf(
			"This organization does not allow %s integrations. An owner or admin can change which ones may be added under OpenLoc Integration Store → Allowed integrations.", tierLabels[res.Tier])}
	}
	return res, nil
}

// tierLabels are the names the UI and the help pages give each trust level.
var tierLabels = map[string]string{
	extsign.TierVerified:   "verified",
	extsign.TierSideloaded: "custom",
}

// errKeyChanged is the message for an update not signed with the installed
// developer key.
const errKeyChanged = "This zip is not signed with the developer key of the version you have. Remove the integration first, then add it again."
