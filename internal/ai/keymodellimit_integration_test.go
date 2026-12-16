package ai_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/aiusage"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type modelLimitJSON struct {
	Model       string `json:"model"`
	TokensLimit *int64 `json:"tokens_limit"`
	Tokens      int64  `json:"tokens"`
}

// String prints a model's limit as a number or "none".
func (m modelLimitJSON) String() string {
	limit := "none"
	if m.TokensLimit != nil {
		limit = fmt.Sprint(*m.TokensLimit)
	}
	return fmt.Sprintf("{%s %s %d}", m.Model, limit, m.Tokens)
}

// listKeyLimits reads the key rows of the Integrations page and returns the
// fixture key's one limit and per-model limits.
func (f *keyUsageFixture) listKeyLimits(t *testing.T) (*int64, []modelLimitJSON) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/ai/vendors/key-usage", nil, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data []struct {
			TokenID     int64            `json:"token_id"`
			TokensLimit *int64           `json:"tokens_limit"`
			ModelLimits []modelLimitJSON `json:"model_limits"`
		}
	}
	testutil.DecodeJSON(t, rec, &resp)
	for _, k := range resp.Data {
		if k.TokenID == f.claude.ID {
			if k.ModelLimits == nil {
				t.Fatal("model_limits is null, want an array")
			}
			return k.TokensLimit, k.ModelLimits
		}
	}
	t.Fatalf("key %d not in the list", f.claude.ID)
	return nil, nil
}

// An owner switches a key between its one limit and limits per model: each
// save replaces the other kind, a model may be on the list with no limit, and
// the list shows each model's tokens this month.
func TestIntegrationKeyModelLimits_SaveAndSwitch(t *testing.T) {
	f := newKeyUsageFixture(t)
	path := fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID)
	now := time.Now()
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-opus-5-5", "mt", 300, 100, now)
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-haiku-5-5", "qe_ape", 50, 0, now)
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-opus-5-5", "mt", 9000, 0, aiusage.MonthStart(now).AddDate(0, -1, 0))

	if code := f.do(t, "PUT", path, map[string]any{"tokens_limit": 5000}); code != http.StatusNoContent {
		t.Fatalf("PUT one limit = %d", code)
	}
	if code := f.do(t, "PUT", path, map[string]any{"model_limits": []map[string]any{
		{"model": "claude-opus-5-5", "tokens_limit": 1000},
		{"model": " claude-sonnet-5-5 ", "tokens_limit": 2000},
		{"model": "claude-haiku-5-5", "tokens_limit": nil},
	}}); code != http.StatusNoContent {
		t.Fatalf("PUT model limits = %d", code)
	}
	one, models := f.listKeyLimits(t)
	if one != nil {
		t.Errorf("one limit after saving per-model limits = %d, want none", *one)
	}
	// haiku is on the list with no limit; its 50 tokens count.
	want := "[{claude-haiku-5-5 none 50} {claude-opus-5-5 1000 400} {claude-sonnet-5-5 2000 0}]"
	if got := fmt.Sprint(models); got != want {
		t.Errorf("model limits = %s, want %s (last month's tokens left out)", got, want)
	}
	if got := f.usage(t, ""); got.TokensLimit != nil {
		t.Errorf("usage box one limit = %v, want none", *got.TokensLimit)
	}

	// Back to one limit: the per-model limits go.
	if code := f.do(t, "PUT", path, map[string]any{"tokens_limit": 7000}); code != http.StatusNoContent {
		t.Fatalf("PUT one limit again = %d", code)
	}
	one, models = f.listKeyLimits(t)
	if one == nil || *one != 7000 || len(models) != 0 {
		t.Errorf("after switching back: one limit %v, model limits %v; want 7000 and none", one, models)
	}

	// An empty list clears the per-model limits and leaves no limit at all.
	if code := f.do(t, "PUT", path, map[string]any{"model_limits": []map[string]any{}}); code != http.StatusNoContent {
		t.Fatalf("PUT empty model limits = %d", code)
	}
	if one, models = f.listKeyLimits(t); one != nil || len(models) != 0 {
		t.Errorf("after an empty list: one limit %v, model limits %v; want neither", one, models)
	}
}

// A body with both kinds, neither, a model twice, a blank model or a bad
// number is refused and changes nothing.
func TestIntegrationKeyModelLimits_RefusesBadInput(t *testing.T) {
	f := newKeyUsageFixture(t)
	path := fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID)
	good := []map[string]any{{"model": "claude-opus-5-5", "tokens_limit": 1000}}
	if code := f.do(t, "PUT", path, map[string]any{"model_limits": good}); code != http.StatusNoContent {
		t.Fatalf("PUT = %d", code)
	}
	tooMany := make([]map[string]any, 201)
	for i := range tooMany {
		tooMany[i] = map[string]any{"model": fmt.Sprintf("m-%d", i), "tokens_limit": 1}
	}
	for name, body := range map[string]map[string]any{
		"both":          {"tokens_limit": 5, "model_limits": good},
		"null list":     {"model_limits": nil},
		"twice":         {"model_limits": []map[string]any{{"model": "a", "tokens_limit": 1}, {"model": "a ", "tokens_limit": 2}}},
		"blank name":    {"model_limits": []map[string]any{{"model": "  ", "tokens_limit": 1}}},
		"too long name": {"model_limits": []map[string]any{{"model": strings.Repeat("m", 201), "tokens_limit": 1}}},
		"zero":          {"model_limits": []map[string]any{{"model": "a", "tokens_limit": 0}}},
		"too big":       {"model_limits": []map[string]any{{"model": "a", "tokens_limit": 2_000_000_000_000_000}}},
		"too many":      {"model_limits": tooMany},
	} {
		if code := f.do(t, "PUT", path, body); code != http.StatusBadRequest {
			t.Errorf("%s: PUT = %d, want 400", name, code)
		}
	}
	if _, models := f.listKeyLimits(t); len(models) != 1 || models[0].Model != "claude-opus-5-5" || models[0].TokensLimit == nil || *models[0].TokensLimit != 1000 {
		t.Errorf("model limits after the refused bodies = %v, want the first save", models)
	}
}

// Another organization's key is not found, and its model limits are not
// touched or listed.
func TestIntegrationKeyModelLimits_TenantScope(t *testing.T) {
	f := newKeyUsageFixture(t)
	other := testutil.SeedTenant(t, f.q, "KeyUsageOther")
	theirs := testutil.SeedAIVendorToken(t, f.q, other.ID, "claude", "theirs", "ENC(y)")
	ctx := context.Background()
	if err := f.q.InsertAIKeyModelLimits(ctx, db.InsertAIKeyModelLimitsParams{
		TokenID: theirs.ID, TenantID: other.ID, Models: []string{"claude-opus-5-5"}, TokensLimits: []int64{42},
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	code := f.do(t, "PUT", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", theirs.ID),
		map[string]any{"model_limits": []map[string]any{{"model": "claude-opus-5-5", "tokens_limit": 9}}})
	if code != http.StatusNotFound {
		t.Errorf("PUT on another organization's key = %d, want 404", code)
	}
	rows, err := f.q.ListAIKeyModelLimitUsage(ctx, db.ListAIKeyModelLimitUsageParams{TenantID: other.ID, FromAt: monthStart(), ToAt: monthEnd()})
	if err != nil || len(rows) != 1 || rows[0].TokensLimit == nil || *rows[0].TokensLimit != 42 {
		t.Errorf("their model limits = %v (%v), want the seeded 42", rows, err)
	}
	if _, models := f.listKeyLimits(t); len(models) != 0 {
		t.Errorf("our list shows model limits %v, want none", models)
	}
}

// A list of models saved on the limit route reaches the limiter at once: it
// refuses a model at its limit and a model off the list, and lets a listed
// model with no limit through.
func TestIntegrationKeyModelLimits_ReachTheCallsAtOnce(t *testing.T) {
	f := newKeyUsageFixture(t)
	limits := aiusage.NewLimiter(f.q, nil)
	f.router = apptest.NewTestRouterWithKeyLimits(f.pool, limits)
	ctx := context.Background()
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-opus-5-5", "mt", 1000, 0, time.Now())
	if err := limits.Check(ctx, f.tenant.ID, f.claude.ID, "claude-opus-5-5"); err != nil {
		t.Fatalf("Check with no limit = %v", err)
	}
	if code := f.do(t, "PUT", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID),
		map[string]any{"model_limits": []map[string]any{
			{"model": "claude-opus-5-5", "tokens_limit": 1000}, {"model": "claude-haiku-5-5", "tokens_limit": nil},
		}}); code != http.StatusNoContent {
		t.Fatalf("PUT = %d", code)
	}
	var le *aiusage.LimitError
	if err := limits.Check(ctx, f.tenant.ID, f.claude.ID, "claude-opus-5-5"); !errors.As(err, &le) || le.Model != "claude-opus-5-5" || le.Limit != 1000 {
		t.Errorf("Check on the limited model = %v, want its LimitError", err)
	}
	if err := limits.Check(ctx, f.tenant.ID, f.claude.ID, "claude-haiku-5-5"); err != nil {
		t.Errorf("Check on a listed model with no limit = %v, want nil", err)
	}
	if err := limits.Check(ctx, f.tenant.ID, f.claude.ID, "claude-sonnet-5-5"); !errors.As(err, &le) || !le.Off {
		t.Errorf("Check on a model off the list = %v, want an Off LimitError", err)
	}
}

func monthStart() pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: aiusage.MonthStart(time.Now()), Valid: true}
}

func monthEnd() pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: aiusage.MonthStart(time.Now()).AddDate(0, 1, 0), Valid: true}
}
