package aiusage_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/aiusage"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// warnings records each warning as "model level limit" ("-" for the key's
// own limit).
type warnings struct{ got []string }

func (w *warnings) WarnKeyLimit(_ context.Context, _, _ int64, model string, level int, limit int64) error {
	if model == "" {
		model = "-"
	}
	w.got = append(w.got, fmt.Sprintf("%s %d %d", model, level, limit))
	return nil
}

// A model's limit stops calls to that model only, counts the calls recorded
// in this process before the next read, and warns once per level with the
// model named; a model on the list with no limit goes on, with no warning.
func TestIntegrationLimiter_ModelLimitStopsThatModelOnly(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "ModelLimit")
	key := testutil.SeedAIVendorToken(t, q, tenant.ID, "claude", "prod", "ENC(x)")
	ctx := context.Background()
	if err := q.InsertAIKeyModelLimits(ctx, db.InsertAIKeyModelLimitsParams{
		TokenID: key.ID, TenantID: tenant.ID, Models: []string{"opus", "haiku"}, TokensLimits: []int64{100, 0},
	}); err != nil {
		t.Fatalf("InsertAIKeyModelLimits: %v", err)
	}
	w := &warnings{}
	cq := &countingQuerier{Querier: q}
	limits := aiusage.NewLimiter(cq, w)
	store := aiusage.NewStore(q).WithLimiter(limits)
	ctx = aiusage.WithMeta(ctx, aiusage.Meta{TenantID: tenant.ID, Purpose: "mt", TokenID: key.ID})

	sent := 0
	for range 5 {
		if err := limits.Check(ctx, tenant.ID, key.ID, "opus"); err != nil {
			var le *aiusage.LimitError
			if !errors.As(err, &le) || le.Model != "opus" || le.Limit != 100 {
				t.Fatalf("Check = %v, want opus's LimitError", err)
			}
			break
		}
		sent++
		store.Record(ctx, "claude", "opus", aiusage.Usage{InputTokens: 30, OutputTokens: 15})
	}
	// 45 tokens a call: the second reaches 90 (a warning), the third 135.
	if sent != 3 {
		t.Errorf("sent %d calls of 45 tokens under a limit of 100, want 3", sent)
	}
	if n := cq.reads.Load(); n != 1 {
		t.Errorf("read the totals %d times, want 1: the cache counts the recorded calls per model", n)
	}
	for range 3 {
		store.Record(ctx, "claude", "haiku", aiusage.Usage{InputTokens: 500})
		if err := limits.Check(ctx, tenant.ID, key.ID, "haiku"); err != nil {
			t.Fatalf("Check on a model with no limit = %v, want nil", err)
		}
	}
	if got := fmt.Sprint(w.got); got != "[opus 80 100 opus 100 100]" {
		t.Errorf("warnings = %s, want opus at 80%% then at 100%%, once each", got)
	}
}

// A key with a list of models refuses every other model, a model the
// provider added later included, before any provider call; a key with no list
// calls any model.
func TestIntegrationLimiter_ModelOffTheListIsRefused(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "ModelList")
	listed := testutil.SeedAIVendorToken(t, q, tenant.ID, "claude", "listed", "ENC(x)")
	open := testutil.SeedAIVendorToken(t, q, tenant.ID, "claude", "open", "ENC(y)")
	ctx := context.Background()
	if err := q.InsertAIKeyModelLimits(ctx, db.InsertAIKeyModelLimitsParams{
		TokenID: listed.ID, TenantID: tenant.ID, Models: []string{"opus"}, TokensLimits: []int64{0},
	}); err != nil {
		t.Fatalf("InsertAIKeyModelLimits: %v", err)
	}
	w := &warnings{}
	limits := aiusage.NewLimiter(q, w)

	if err := limits.Check(ctx, tenant.ID, listed.ID, "opus"); err != nil {
		t.Errorf("Check on the listed model = %v, want nil", err)
	}
	for _, model := range []string{"haiku", "opus-next"} {
		err := limits.Check(ctx, tenant.ID, listed.ID, model)
		var le *aiusage.LimitError
		if !errors.As(err, &le) || !le.Off || le.Model != model {
			t.Errorf("Check on %s, off the key's list = %v, want an Off LimitError naming it", model, err)
		}
		if err := limits.Check(ctx, tenant.ID, open.ID, model); err != nil {
			t.Errorf("Check on %s with a key that has no list = %v, want nil", model, err)
		}
	}
	if len(w.got) != 0 {
		t.Errorf("warnings = %v, want none: an off model is no limit reached", w.got)
	}
}

// The key's one limit and a model's limit warn apart: the same level and
// limit on both is two warnings, from the limiter and from the claims table.
func TestIntegrationLimiter_KeyAndModelWarnApart(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "ModelLimitWarn")
	key := testutil.SeedAIVendorToken(t, q, tenant.ID, "claude", "prod", "ENC(x)")
	ctx := context.Background()
	limit := int64(125)
	if err := q.UpsertAIKeyLimit(ctx, db.UpsertAIKeyLimitParams{TokenID: key.ID, TenantID: tenant.ID, TokensLimit: &limit}); err != nil {
		t.Fatalf("UpsertAIKeyLimit: %v", err)
	}
	if err := q.InsertAIKeyModelLimits(ctx, db.InsertAIKeyModelLimitsParams{
		TokenID: key.ID, TenantID: tenant.ID, Models: []string{"opus"}, TokensLimits: []int64{limit},
	}); err != nil {
		t.Fatalf("InsertAIKeyModelLimits: %v", err)
	}
	w := &warnings{}
	limits := aiusage.NewLimiter(q, w)
	store := aiusage.NewStore(q).WithLimiter(limits)
	ctx = aiusage.WithMeta(ctx, aiusage.Meta{TenantID: tenant.ID, Purpose: "mt", TokenID: key.ID})
	// 110 of 125 tokens: 88% of both the key's limit and opus's.
	store.Record(ctx, "claude", "opus", aiusage.Usage{InputTokens: 100, OutputTokens: 10})
	for range 2 {
		if err := limits.Check(ctx, tenant.ID, key.ID, "opus"); err != nil {
			t.Fatalf("Check at 88%% = %v, want nil", err)
		}
	}
	if got := fmt.Sprint(w.got); got != "[- 80 125 opus 80 125]" {
		t.Errorf("warnings = %s, want the key and opus at 80%%, once each", got)
	}

	month := aiusage.MonthStart(time.Now())
	again, err := q.ClaimAIKeyLimitNotice(ctx, db.ClaimAIKeyLimitNoticeParams{
		TokenID: key.ID, Month: pgDate(month), Model: "opus", Level: 80, LimitValue: limit,
	})
	if err != nil || len(again) != 0 {
		t.Errorf("claim for opus at 80%% again = %v (%v), want none: the limiter claimed it", again, err)
	}
}

// A model limit belongs to its organization: another organization's id
// with the key reads no model limits and stops nothing.
func TestIntegrationLimiter_ModelLimitTenantScope(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	owner := testutil.SeedTenant(t, q, "ModelLimitOwner")
	other := testutil.SeedTenant(t, q, "ModelLimitOther")
	key := testutil.SeedAIVendorToken(t, q, owner.ID, "claude", "prod", "ENC(x)")
	ctx := context.Background()
	if err := q.InsertAIKeyModelLimits(ctx, db.InsertAIKeyModelLimitsParams{
		TokenID: key.ID, TenantID: owner.ID, Models: []string{"opus"}, TokensLimits: []int64{10},
	}); err != nil {
		t.Fatalf("InsertAIKeyModelLimits: %v", err)
	}
	store := aiusage.NewStore(q)
	store.Record(aiusage.WithMeta(ctx, aiusage.Meta{TenantID: owner.ID, Purpose: "mt", TokenID: key.ID}),
		"claude", "opus", aiusage.Usage{InputTokens: 50})

	month := aiusage.MonthStart(time.Now())
	span := db.ListAIKeyModelLimitUsageParams{
		FromAt: pgtype.Timestamptz{Time: month, Valid: true}, ToAt: pgtype.Timestamptz{Time: month.AddDate(0, 1, 0), Valid: true},
		TokenID: &key.ID,
	}
	span.TenantID = owner.ID
	if rows, err := q.ListAIKeyModelLimitUsage(ctx, span); err != nil || len(rows) != 1 {
		t.Fatalf("owner's model limits = %v (%v), want one", rows, err)
	}
	span.TenantID = other.ID
	if rows, err := q.ListAIKeyModelLimitUsage(ctx, span); err != nil || len(rows) != 0 {
		t.Errorf("model limits read as another organization = %v (%v), want none", rows, err)
	}
	if err := aiusage.NewLimiter(q, nil).Check(ctx, other.ID, key.ID, "opus"); err != nil {
		t.Errorf("Check as another organization = %v, want nil", err)
	}
	if err := aiusage.NewLimiter(q, nil).Check(ctx, owner.ID, key.ID, "opus"); err == nil {
		t.Error("Check as the owner = nil, want opus's LimitError")
	}
}

func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }
