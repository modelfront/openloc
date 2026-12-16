package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/ai"
	"openloc/internal/aiusage"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

type keyUsageFixture struct {
	pool   *pgxpool.Pool
	q      db.Querier
	router chi.Router
	tenant db.Tenant
	owner  db.User
	claude db.AiVendorToken
}

func newKeyUsageFixture(t *testing.T) *keyUsageFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	f := &keyUsageFixture{pool: pool, q: q, router: apptest.NewTestRouter(pool)}
	f.tenant = testutil.SeedTenant(t, q, "KeyUsage")
	f.owner = testutil.SeedUserWithRole(t, q, f.tenant.ID, "owner@keyusage.test", "pass", "owner")
	f.claude = testutil.SeedAIVendorToken(t, q, f.tenant.ID, "claude", "prod", "ENC(x)")
	return f
}

func (f *keyUsageFixture) spend(t *testing.T, tenantID, tokenID int64, model, purpose string, in, out int64, at time.Time) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `
		INSERT INTO ai_usage_events (tenant_id, purpose, provider, model, token_id, input_tokens, output_tokens, created_at)
		VALUES ($1, $2, 'claude', $3, $4, $5, $6, $7)`, tenantID, purpose, model, tokenID, in, out, at); err != nil {
		t.Fatalf("seed usage: %v", err)
	}
}

func (f *keyUsageFixture) do(t *testing.T, method, path string, body any) int {
	t.Helper()
	return testutil.DoRequestWithRole(t, f.router, method, path, body, f.owner.ID, f.tenant.ID, "owner").Code
}

type monthUsage struct {
	TokenID      int64  `json:"token_id"`
	Month        string `json:"month"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	TokensLimit  *int64 `json:"tokens_limit"`
	Models       []struct {
		Model        string `json:"model"`
		Purpose      string `json:"purpose"`
		InputTokens  int64  `json:"input_tokens"`
		OutputTokens int64  `json:"output_tokens"`
		Calls        int64  `json:"calls"`
	} `json:"models"`
}

func (f *keyUsageFixture) usage(t *testing.T, query string) monthUsage {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "GET",
		fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/usage%s", f.claude.ID, query), nil, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct{ Data monthUsage }
	testutil.DecodeJSON(t, rec, &resp)
	return resp.Data
}

// An owner sets a key's limit and reads it back with the key's tokens of
// the month per model and purpose; another key's tokens, another month's and
// another organization's are not in it.
func TestIntegrationKeyUsage_LimitAndMonthPerModel(t *testing.T) {
	f := newKeyUsageFixture(t)
	now := time.Now()
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-opus-5-5", "mt", 4000, 1000, now)
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-opus-5-5", "mt", 1000, 500, now)
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-haiku-5-5", "qe_ape", 300, 30, now)
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-opus-5-5", "mt", 9999, 9999, aiusage.MonthStart(now).Add(-time.Hour))
	second := testutil.SeedAIVendorToken(t, f.q, f.tenant.ID, "claude", "second", "ENC(y)")
	f.spend(t, f.tenant.ID, second.ID, "claude-opus-5-5", "mt", 777, 777, now)

	if code := f.do(t, "PUT", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID),
		map[string]any{"tokens_limit": 2_000_000}); code != http.StatusNoContent {
		t.Fatalf("PUT limit = %d, want 204", code)
	}

	got := f.usage(t, "")
	if got.Month != now.UTC().Format("2006-01") {
		t.Errorf("month = %q, want this month", got.Month)
	}
	if got.TokensLimit == nil || *got.TokensLimit != 2_000_000 {
		t.Errorf("limit = %v, want 2000000", got.TokensLimit)
	}
	if got.InputTokens != 5300 || got.OutputTokens != 1530 {
		t.Errorf("month tokens = %d/%d, want 5300/1530", got.InputTokens, got.OutputTokens)
	}
	if len(got.Models) != 2 || got.Models[0].Model != "claude-opus-5-5" || got.Models[0].Purpose != "mt" ||
		got.Models[0].InputTokens != 5000 || got.Models[0].OutputTokens != 1500 || got.Models[0].Calls != 2 ||
		got.Models[1].Model != "claude-haiku-5-5" || got.Models[1].Purpose != "qe_ape" {
		t.Errorf("models = %+v, want opus mt 5000/1500 in 2 calls, then haiku qe_ape", got.Models)
	}

	last := f.usage(t, "?month="+aiusage.MonthStart(now).AddDate(0, -1, 0).Format("2006-01"))
	if last.InputTokens != 9999 {
		t.Errorf("last month input = %d, want 9999", last.InputTokens)
	}

	if code := f.do(t, "PUT", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID),
		map[string]any{"tokens_limit": 10}); code != http.StatusNoContent {
		t.Fatalf("second PUT = %d, want 204", code)
	}
	got = f.usage(t, "")
	if got.TokensLimit == nil || *got.TokensLimit != 10 {
		t.Errorf("limit after second PUT = %v, want 10", got.TokensLimit)
	}

	// The list holds every language model key with its month and limits.
	rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/ai/vendors/key-usage", nil, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var list struct{ Data []monthUsage }
	testutil.DecodeJSON(t, rec, &list)
	byID := map[int64]monthUsage{}
	for _, k := range list.Data {
		byID[k.TokenID] = k
	}
	if k := byID[f.claude.ID]; k.InputTokens != 5300 || k.OutputTokens != 1530 || k.TokensLimit == nil || *k.TokensLimit != 10 {
		t.Errorf("list row for the key = %+v", k)
	}
	if k := byID[second.ID]; k.InputTokens != 777 || k.TokensLimit != nil {
		t.Errorf("list row for the second key = %+v", k)
	}
}

// Another organization's key is not found, for reading or for a limit, and
// its tokens never reach this organization's list. The key must sit under
// the provider of the path, and only language model keys have usage.
func TestIntegrationKeyUsage_TenantAndProviderScope(t *testing.T) {
	f := newKeyUsageFixture(t)
	other := testutil.SeedTenant(t, f.q, "OtherOrg")
	otherKey := testutil.SeedAIVendorToken(t, f.q, other.ID, "claude", "theirs", "ENC(z)")
	f.spend(t, other.ID, otherKey.ID, "claude-opus-5-5", "mt", 50, 50, time.Now())
	deepl := testutil.SeedAIVendorToken(t, f.q, f.tenant.ID, "deepl", "mt", "ENC(d)")

	for _, tc := range []struct {
		name, method, path string
	}{
		{"read another org's key", "GET", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/usage", otherKey.ID)},
		{"limit another org's key", "PUT", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", otherKey.ID)},
		{"wrong provider in the path", "PUT", fmt.Sprintf("/api/ai/vendors/openai/tokens/%d/limit", f.claude.ID)},
		{"MT key", "PUT", fmt.Sprintf("/api/ai/vendors/deepl/tokens/%d/limit", deepl.ID)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if code := f.do(t, tc.method, tc.path, map[string]any{"tokens_limit": 5}); code != http.StatusNotFound {
				t.Errorf("%s %s = %d, want 404", tc.method, tc.path, code)
			}
		})
	}
	if _, err := f.q.GetAIKeyLimit(context.Background(), db.GetAIKeyLimitParams{TokenID: otherKey.ID, TenantID: other.ID}); err == nil {
		t.Error("a limit was written on another organization's key")
	}

	rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/ai/vendors/key-usage", nil, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var list struct{ Data []monthUsage }
	testutil.DecodeJSON(t, rec, &list)
	if len(list.Data) != 1 || list.Data[0].TokenID != f.claude.ID {
		t.Errorf("list = %+v, want only this org's Claude key (not the DeepL key, not the other org's)", list.Data)
	}
}

// Owners and admins only: a project manager reads keys on Integrations, but
// neither the tokens nor the limits.
func TestIntegrationKeyUsage_OwnerAdminOnly(t *testing.T) {
	f := newKeyUsageFixture(t)
	for _, role := range []string{"manager", "linguist"} {
		user := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, role+"@keyusage.test", "pass", role)
		for _, rt := range []struct{ method, path string }{
			{"GET", "/api/ai/vendors/key-usage"},
			{"GET", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/usage", f.claude.ID)},
			{"PUT", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID)},
		} {
			rec := testutil.DoRequestWithRole(t, f.router, rt.method, rt.path, map[string]any{"tokens_limit": 5}, user.ID, f.tenant.ID, role)
			if rec.Code != http.StatusForbidden {
				t.Errorf("%s %s as %s = %d, want 403", rt.method, rt.path, role, rec.Code)
			}
		}
	}
	admin := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "admin@keyusage.test", "pass", "admin")
	rec := testutil.DoRequestWithRole(t, f.router, "PUT", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID),
		map[string]any{"tokens_limit": 5}, admin.ID, f.tenant.ID, "admin")
	testutil.AssertStatus(t, rec, http.StatusNoContent)
}

// A limit is a whole number above 0; a month is one of the last 12.
func TestIntegrationKeyUsage_RefusesBadInput(t *testing.T) {
	f := newKeyUsageFixture(t)
	path := fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID)
	for _, body := range []map[string]any{
		{"tokens_limit": 0},
		{"tokens_limit": -5},
		{"tokens_limit": 2_000_000_000_000_000},
	} {
		if code := f.do(t, "PUT", path, body); code != http.StatusBadRequest {
			t.Errorf("PUT %v = %d, want 400", body, code)
		}
	}
	if _, err := f.q.GetAIKeyLimit(context.Background(), db.GetAIKeyLimitParams{TokenID: f.claude.ID, TenantID: f.tenant.ID}); err == nil {
		t.Error("a refused limit was saved")
	}
	now := aiusage.MonthStart(time.Now())

	// A body without tokens_limit (an old client's input and output limits,
	// or nothing) is refused, never read as "no limit".
	if code := f.do(t, "PUT", path, map[string]any{"tokens_limit": 5000}); code != http.StatusNoContent {
		t.Fatalf("PUT 5000 = %d", code)
	}
	for _, body := range []map[string]any{{}, {"input_tokens_limit": 100, "output_tokens_limit": nil}} {
		if code := f.do(t, "PUT", path, body); code != http.StatusBadRequest {
			t.Errorf("PUT %v = %d, want 400", body, code)
		}
	}
	got, err := f.q.GetAIKeyLimit(context.Background(), db.GetAIKeyLimitParams{TokenID: f.claude.ID, TenantID: f.tenant.ID})
	if err != nil || got == nil || *got != 5000 {
		t.Errorf("limit after the refused bodies = %v (%v), want 5000", got, err)
	}
	// An explicit null clears it.
	if code := f.do(t, "PUT", path, map[string]any{"tokens_limit": nil}); code != http.StatusNoContent {
		t.Fatalf("PUT null = %d, want 204", code)
	}
	if got, err := f.q.GetAIKeyLimit(context.Background(), db.GetAIKeyLimitParams{TokenID: f.claude.ID, TenantID: f.tenant.ID}); err != nil || got != nil {
		t.Errorf("limit after PUT null = %v (%v), want none", got, err)
	}
	for _, month := range []string{"2026-13", "nope", now.AddDate(0, 1, 0).Format("2006-01"), now.AddDate(0, -12, 0).Format("2006-01")} {
		if code := f.do(t, "GET", fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/usage?month=%s", f.claude.ID, month), nil); code != http.StatusBadRequest {
			t.Errorf("month %q = %d, want 400", month, code)
		}
	}
}

// A warning rings the bell of the organization's owners and admins, not its
// managers, names the key and the limit, and opens the key's Integrations
// page.
func TestIntegrationKeyLimitWarner_RingsOwnersAndAdmins(t *testing.T) {
	f := newKeyUsageFixture(t)
	admin := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "admin@keyusage.test", "pass", "admin")
	manager := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "pm@keyusage.test", "pass", "manager")
	w := ai.NewKeyLimitWarner(f.q, notification.NewService(f.q, nil))

	if err := w.WarnKeyLimit(context.Background(), f.tenant.ID, f.claude.ID, "", 100, 2_500_000); err != nil {
		t.Fatalf("WarnKeyLimit: %v", err)
	}

	rows, err := f.pool.Query(context.Background(), `
		SELECT user_id, event_type, subject, body_preview, link_path FROM notifications WHERE tenant_id = $1 ORDER BY user_id`, f.tenant.ID)
	if err != nil {
		t.Fatalf("read notifications: %v", err)
	}
	defer rows.Close()
	got := map[int64]bool{}
	for rows.Next() {
		var user int64
		var typ, subject, body string
		var link *string
		if err := rows.Scan(&user, &typ, &subject, &body, &link); err != nil {
			t.Fatalf("scan: %v", err)
		}
		got[user] = true
		if typ != "ai_key_limit" || subject != `Claude key "prod" reached its monthly token limit` ||
			!strings.Contains(body, "2,500,000 tokens") || link == nil || *link != "/integrations/claude" {
			t.Errorf("notification = %q %q %q %v", typ, subject, body, link)
		}
	}
	if !got[f.owner.ID] || !got[admin.ID] || got[manager.ID] || len(got) != 2 {
		t.Errorf("recipients = %v, want the owner %d and the admin %d only", got, f.owner.ID, admin.ID)
	}
}

// A limit saved on the limit route reaches the limiter the AI calls share at
// once: a key refused at its old limit is let through by the next call.
func TestIntegrationKeyUsage_RaisedLimitReachesTheCallsAtOnce(t *testing.T) {
	f := newKeyUsageFixture(t)
	limits := aiusage.NewLimiter(f.q, nil)
	f.router = apptest.NewTestRouterWithKeyLimits(f.pool, limits)
	ctx := context.Background()
	path := fmt.Sprintf("/api/ai/vendors/claude/tokens/%d/limit", f.claude.ID)
	if code := f.do(t, "PUT", path, map[string]any{"tokens_limit": 1000}); code != http.StatusNoContent {
		t.Fatalf("PUT limit = %d", code)
	}
	f.spend(t, f.tenant.ID, f.claude.ID, "claude-opus-5-5", "mt", 1000, 0, time.Now())
	var le *aiusage.LimitError
	if err := limits.Check(ctx, f.tenant.ID, f.claude.ID, ""); !errors.As(err, &le) {
		t.Fatalf("Check at the limit = %v, want a LimitError", err)
	}
	if code := f.do(t, "PUT", path, map[string]any{"tokens_limit": 5000}); code != http.StatusNoContent {
		t.Fatalf("PUT raised limit = %d", code)
	}
	if err := limits.Check(ctx, f.tenant.ID, f.claude.ID, ""); err != nil {
		t.Fatalf("Check right after the raise = %v, want nil", err)
	}
}

// Usage and limits cover the organization's own language model integration
// and leave out a QE/APE extension, which bills by other units.
func TestIntegrationKeyUsage_OwnLanguageModelIntegrationOnly(t *testing.T) {
	f := newKeyUsageFixture(t)
	f.router = apptest.NewTestRouterWithExtensions(f.pool, file.NewMemoryStore(), nil)
	apptest.SeedExtension(t, f.q, f.tenant.ID, "ownllm", extsdk.CapabilityAI)
	apptest.SeedExtension(t, f.q, f.tenant.ID, "ownqe", extsdk.CapabilityQE)
	llmKey := apptest.ConnectExtension(t, f.q, f.tenant.ID, "ownllm", "")
	qeKey := apptest.ConnectExtension(t, f.q, f.tenant.ID, "ownqe", "")

	rec := testutil.DoRequestWithRole(t, f.router, "GET", "/api/ai/vendors/key-usage", nil, f.owner.ID, f.tenant.ID, "owner")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET key-usage = %d", rec.Code)
	}
	var listed struct {
		Data []struct {
			TokenID int64 `json:"token_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	ids := map[int64]bool{}
	for _, u := range listed.Data {
		ids[u.TokenID] = true
	}
	if !ids[llmKey] || ids[qeKey] {
		t.Errorf("listed keys %v: want the language model key %d and not the QE key %d", ids, llmKey, qeKey)
	}
	for _, c := range []struct {
		ext  string
		key  int64
		want int
	}{{"ownllm", llmKey, http.StatusNoContent}, {"ownqe", qeKey, http.StatusNotFound}} {
		path := fmt.Sprintf("/api/ai/vendors/ext:%s/tokens/%d/limit", c.ext, c.key)
		if code := f.do(t, "PUT", path, map[string]any{"tokens_limit": 100}); code != c.want {
			t.Errorf("PUT %s = %d, want %d", path, code, c.want)
		}
	}
}
