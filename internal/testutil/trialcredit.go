package testutil

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/trialcredit"
)

// SeedSharedTrial saves the Store's answer for tenantID: a trial that ends
// in a week, with a trial AI credit of creditCents.
func SeedSharedTrial(t testing.TB, q db.Querier, tenantID, creditCents int64) {
	t.Helper()
	ends := pgtype.Timestamptz{Time: time.Now().Add(7 * 24 * time.Hour), Valid: true}
	if err := q.SaveSharedOrgAccess(context.Background(), db.SaveSharedOrgAccessParams{TenantID: tenantID,
		State: "trial", AccessEndsAt: ends, AiCreditCents: creditCents}); err != nil {
		t.Fatalf("seed shared trial: %v", err)
	}
}

// TestTrialCredit is a trial AI credit on a server the Store shares, at
// US$3 per million input tokens and US$15 per million output tokens.
func TestTrialCredit(t testing.TB, q db.Querier) *trialcredit.Service {
	t.Helper()
	svc := trialcredit.New(context.Background(), q, config.TrialAICredit{
		Model: "eu.anthropic.claude-test", Region: "eu-central-1", InputPrice: "3", OutputPrice: "15",
	}, func(context.Context) (bool, error) { return true, nil })
	if svc == nil {
		t.Fatal("trial AI credit not built")
	}
	return svc
}
