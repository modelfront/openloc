package extension

import (
	"slices"
	"testing"

	"openloc/pkg/extsign"
)

func TestTierLabels_CoverEveryTier(t *testing.T) {
	for _, tier := range extsign.Tiers {
		if tierLabels[tier] == "" {
			t.Errorf("trust level %q has no label for the refusal message", tier)
		}
	}
}

// A stored tier is verified or else sideloaded; a policy keeps only the two
// levels, in canonical order.
func TestStoredTiers_ReadAsTwoLevels(t *testing.T) {
	for stored, want := range map[string]string{
		"verified": extsign.TierVerified, "sideloaded": extsign.TierSideloaded, "": extsign.TierSideloaded,
	} {
		if got := TierOf(stored); got != want {
			t.Errorf("TierOf(%q) = %q, want %q", stored, got, want)
		}
	}
	got := canonicalTiers([]string{"sideloaded", "unknown", "verified"})
	if !slices.Equal(got, []string{extsign.TierVerified, extsign.TierSideloaded}) {
		t.Errorf("canonicalTiers = %v, want [verified sideloaded]", got)
	}
}
