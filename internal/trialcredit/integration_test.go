package trialcredit_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/trialcredit"
)

func status(t *testing.T, svc *trialcredit.Service, tenantID int64) trialcredit.Status {
	t.Helper()
	st, err := svc.Status(context.Background(), tenantID)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	return st
}

// Offered only to an organization's own trial that has not ended, with a
// limit; turned on, it counts each call's cost, also of a call whose request
// was cut, and the Store's next answer changes the limit and leaves on and
// spent as they are. Another organization's credit never moves.
func TestIntegrationTrialCredit_OfferCountAndStoreAnswer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	svc := testutil.TestTrialCredit(t, q)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, acme.ID, 1000)
	other := testutil.SeedTenant(t, q, "Other")
	testutil.SeedSharedTrial(t, q, other.ID, 1000)

	if st := status(t, svc, acme.ID); !st.Offered || st.Assistant.On || st.Translation.On || st.Assistant.LimitCents != 1000 || st.Translation.LimitCents != 1000 {
		t.Fatalf("new trial: %+v", st)
	}
	if _, err := svc.SetOn(ctx, acme.ID, owner.ID, trialcredit.Assistant, true); err != nil {
		t.Fatalf("turn on: %v", err)
	}
	// 1M input tokens at US$3 and 100k output tokens at US$15: US$4.50,
	// counted although the request that made the call is gone.
	cut, cancel := context.WithCancel(ctx)
	cancel()
	svc.Count(cut, acme.ID, trialcredit.Assistant, 1_000_000, 100_000)
	st := status(t, svc, acme.ID)
	if !st.Assistant.Active() || st.Assistant.SpentCents != 450 {
		t.Fatalf("after one call: %+v active=%v", st, st.Assistant.Active())
	}

	if st := status(t, svc, other.ID); st.Assistant.On || st.Assistant.SpentCents != 0 {
		t.Fatalf("the other organization's credit moved: %+v", st)
	}

	// Staff raise the limit to US$20: the answer keeps on and spent.
	testutil.SeedSharedTrial(t, q, acme.ID, 2000)
	if st := status(t, svc, acme.ID); !st.Assistant.On || st.Assistant.SpentCents != 450 || st.Assistant.LimitCents != 2000 {
		t.Fatalf("after the Store's answer: %+v", st)
	}

	// Translation spends from its own budget: US$0.30.
	svc.Count(ctx, acme.ID, trialcredit.Translation, 100_000, 0)
	if st := status(t, svc, acme.ID); st.Assistant.SpentCents != 450 || st.Translation.SpentCents != 30 {
		t.Fatalf("after a translation call: %+v", st)
	}

	// The daily report carries what both budgets spent, in US cents.
	report, err := appstore.NewService(q, nil, appstore.Config{StoreURL: "http://localhost:1"}).Report(ctx, "OpenLoc", "ops@example.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	spent := map[string]int64{}
	for _, o := range report.Organizations {
		spent[o.ID] = o.AICreditSpentCents
	}
	if spent[strconv.FormatInt(acme.ID, 10)] != 480 || spent[strconv.FormatInt(other.ID, 10)] != 0 {
		t.Fatalf("report spent: %v", spent)
	}

	// Past the limit: used up.
	svc.Count(ctx, acme.ID, trialcredit.Assistant, 10_000_000, 0)
	if st := status(t, svc, acme.ID); st.Assistant.Active() || !st.Assistant.UsedUp() {
		t.Fatalf("past the limit: %+v", st)
	}

	// The trial ends: no longer offered, so the chat says it ended.
	if err := q.SaveSharedOrgAccess(ctx, db.SaveSharedOrgAccessParams{TenantID: acme.ID, State: "trial",
		AccessEndsAt: pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true}, AiCreditCents: 2000}); err != nil {
		t.Fatal(err)
	}
	if st := status(t, svc, acme.ID); st.Offered || !st.Assistant.Ended() {
		t.Fatalf("trial ended: %+v", st)
	}
	if _, err := svc.SetOn(ctx, acme.ID, owner.ID, trialcredit.Assistant, true); !errors.Is(err, trialcredit.ErrNotOffered) {
		t.Errorf("turn on after the trial: err = %v, want ErrNotOffered", err)
	}

	// A test organization and a vendor organization never get one, even
	// with a row and a limit of their own.
	testOrg := testutil.SeedTestOrg(t, q, pool, acme.ID, "Acme test")
	vendor := testutil.SeedVendorTenant(t, q, acme.ID, "Vendor")
	for _, id := range []int64{testOrg.ID, vendor.ID} {
		testutil.SeedSharedTrial(t, q, id, 1000)
		if st := status(t, svc, id); st.Offered {
			t.Errorf("organization %d offered: %+v", id, st)
		}
	}

}

// Every member reads the credit; only an owner or admin turns it, and not
// where it is not offered.
func TestIntegrationTrialCredit_Routes(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")
	linguist := testutil.SeedUserWithRole(t, q, acme.ID, "ling@test.com", "pw", "linguist")

	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/trial-ai-credit", nil, linguist.ID, acme.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/trial-ai-credit", map[string]any{"use": "assistant", "on": true}, pm.ID, acme.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	// This server has no credit settings: nothing is offered.
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/trial-ai-credit", map[string]any{"use": "translation", "on": true}, owner.ID, acme.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusConflict)
	// A turn names the budget it turns.
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/trial-ai-credit", map[string]any{"on": true}, owner.ID, acme.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}

// The organization's own owner turns the credit on and off through the
// handler, and the person who turned it on is kept; an operator signed in as
// the organization may not, and another organization reads its own credit.
func TestIntegrationTrialCredit_HandlerSetsOwnCreditOnly(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	h := trialcredit.NewHandler(testutil.TestTrialCredit(t, q))
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, acme.ID, 1000)
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@example.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, other.ID, 1000)

	do := func(claims auth.Claims, serve http.HandlerFunc, method, body string, want int) trialcredit.Status {
		t.Helper()
		claims.Scope, claims.Role = auth.ScopeTenant, "owner"
		req := httptest.NewRequest(method, "/", strings.NewReader(body))
		req = req.WithContext(auth.WithClaims(req.Context(), &claims))
		rec := httptest.NewRecorder()
		serve(rec, req)
		testutil.AssertStatus(t, rec, want)
		var r struct {
			Data trialcredit.Status `json:"data"`
		}
		if want == http.StatusOK {
			testutil.DecodeJSON(t, rec, &r)
		}
		return r.Data
	}
	acmeOwner := auth.Claims{TenantID: acme.ID, UserID: owner.ID}

	do(auth.Claims{TenantID: acme.ID, UserID: owner.ID, Impersonated: true}, h.HandleSet, "PUT", `{"use":"assistant","on":true}`, http.StatusForbidden)
	do(auth.Claims{TenantID: acme.ID, UserID: owner.ID, Demo: true, RealUserID: owner.ID}, h.HandleSet, "PUT", `{"use":"assistant","on":true}`, http.StatusForbidden)
	if st := do(acmeOwner, h.HandleGet, "GET", "", http.StatusOK); st.Assistant.On {
		t.Fatalf("an operator or the demo turned the credit on: %+v", st)
	}
	// The one-budget flag, which a pod of the code before this one reads,
	// says translation only while both budgets are on.
	oneBudgetFlag := func() bool {
		t.Helper()
		var flag bool
		if err := pool.QueryRow(context.Background(), `SELECT ai_credit_translation FROM shared_org_access WHERE tenant_id = $1`, acme.ID).Scan(&flag); err != nil {
			t.Fatal(err)
		}
		return flag
	}
	// It starts with the one-budget flag on and both budgets off.
	if _, err := pool.Exec(context.Background(), `UPDATE shared_org_access SET ai_credit_translation = true WHERE tenant_id = $1`, acme.ID); err != nil {
		t.Fatal(err)
	}
	if st := do(acmeOwner, h.HandleSet, "PUT", `{"use":"assistant","on":true}`, http.StatusOK); !st.Assistant.On || st.Translation.On {
		t.Fatalf("turn on: %+v", st)
	}
	if oneBudgetFlag() {
		t.Error("assistant on alone: the one-budget flag is on")
	}
	var by *int64
	if err := pool.QueryRow(context.Background(), `SELECT ai_credit_on_by FROM shared_org_access WHERE tenant_id = $1`, acme.ID).Scan(&by); err != nil || by == nil || *by != owner.ID {
		t.Errorf("turned on by %v (err %v), want %d", by, err, owner.ID)
	}
	if st := do(auth.Claims{TenantID: other.ID, UserID: otherOwner.ID}, h.HandleGet, "GET", "", http.StatusOK); st.Assistant.On {
		t.Errorf("the other organization reads acme's credit: %+v", st)
	}
	do(auth.Claims{TenantID: acme.ID, UserID: owner.ID, Impersonated: true}, h.HandleSet, "PUT", `{"use":"assistant","on":false}`, http.StatusForbidden)
	if st := do(acmeOwner, h.HandleSet, "PUT", `{"use":"translation","on":true}`, http.StatusOK); !st.Assistant.On || !st.Translation.On {
		t.Fatalf("translation on: %+v", st)
	}
	if st := do(auth.Claims{TenantID: other.ID, UserID: otherOwner.ID}, h.HandleGet, "GET", "", http.StatusOK); st.Assistant.On || st.Translation.On {
		t.Errorf("acme's switches reached the other organization: %+v", st)
	}
	if !oneBudgetFlag() {
		t.Error("both budgets on: the one-budget flag is off")
	}
	if st := do(acmeOwner, h.HandleSet, "PUT", `{"use":"translation","on":false}`, http.StatusOK); st.Translation.On || oneBudgetFlag() {
		t.Fatalf("translation off: %+v, one-budget flag %v", st, oneBudgetFlag())
	}
	if st := do(acmeOwner, h.HandleSet, "PUT", `{"use":"translation","on":true}`, http.StatusOK); !st.Translation.On || !oneBudgetFlag() {
		t.Fatalf("translation on again: %+v", st)
	}
	if st := do(acmeOwner, h.HandleSet, "PUT", `{"use":"assistant","on":false}`, http.StatusOK); st.Assistant.On || !st.Translation.On {
		t.Fatalf("turn off: %+v", st)
	}
	if oneBudgetFlag() {
		t.Error("assistant off: the one-budget flag is still on")
	}
	if st := do(acmeOwner, h.HandleSet, "PUT", `{"use":"assistant","on":true}`, http.StatusOK); !st.Assistant.On || !oneBudgetFlag() {
		t.Errorf("assistant on again beside translation: %+v, one-budget flag %v", st, oneBudgetFlag())
	}
}

// A setup that fails leaves translation's credit on, answers 200, and tells
// the team once.
func TestIntegrationTrialCredit_SetupFailureIsReported(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	svc := testutil.TestTrialCredit(t, q)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, acme.ID, 1000)
	rec := errtracktest.Install(t)
	h := trialcredit.NewHandler(svc).WithTranslationOn(func(context.Context, int64) error { return errors.New("setup failed") })
	req := httptest.NewRequest("PUT", "/", strings.NewReader(`{"use":"translation","on":true}`))
	req = req.WithContext(auth.WithClaims(req.Context(), &auth.Claims{Scope: auth.ScopeTenant, TenantID: acme.ID, UserID: owner.ID, Role: "owner"}))
	w := httptest.NewRecorder()
	h.HandleSet(w, req)
	testutil.AssertStatus(t, w, http.StatusOK)
	if st := status(t, svc, acme.ID); !st.Translation.On {
		t.Error("translation's credit is off")
	}
	if n := rec.One(t); !strings.Contains(n.ErrorMessage, "AI translation not set up") {
		t.Errorf("notice = %q", n.ErrorMessage)
	}
}
