package appstore_test

import (
	"strconv"
	"testing"
	"time"

	"openloc/internal/appstore"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/trialcredit"
	"openloc/pkg/storeapi"
)

// The Store gives each budget of the trial AI credit its own limit. A Store
// that names no translation limit gives translation the assistant's; a sent 0
// offers no translation credit. The daily report sends each budget's spend
// and switch, and their sum for a Store that reads only that.
func TestIntegrationAppStore_TrialCreditLimits(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	credit := testutil.TestTrialCredit(t, q)
	ctx := testutil.Ctx()

	absent := testutil.SeedTenant(t, q, "Absent")
	none := testutil.SeedTenant(t, q, "None")
	own := testutil.SeedTenant(t, q, "Own")
	owner := testutil.SeedUserWithRole(t, q, own.ID, "owner@own.example", "pw", "owner")
	ends := time.Now().Add(7 * 24 * time.Hour)
	org := func(id int64, translation *int64) storeapi.OrganizationAccess {
		return storeapi.OrganizationAccess{ID: strconv.FormatInt(id, 10), Plan: storeapi.PlanTrial,
			Access: storeapi.Access{State: storeapi.StateTrial, AccessEndsAt: &ends}, AICreditCents: 1000, AICreditTranslationCents: translation}
	}
	store.orgs = []storeapi.OrganizationAccess{org(absent.ID, nil), org(none.ID, ptr.To(int64(0))), org(own.ID, ptr.To(int64(2500)))}
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		name            string
		id              int64
		translation     int64
		translationOffr bool
	}{
		{"absent: the assistant's limit", absent.ID, 1000, true},
		{"0: none offered", none.ID, 0, false},
		{"its own limit", own.ID, 2500, true},
	} {
		st, err := credit.Status(ctx, c.id)
		if err != nil {
			t.Fatal(err)
		}
		if !st.Assistant.Offered || st.Assistant.LimitCents != 1000 ||
			st.Translation.Offered != c.translationOffr || st.Translation.LimitCents != c.translation {
			t.Errorf("%s: %+v", c.name, st)
		}
	}
	if _, err := credit.SetOn(ctx, none.ID, owner.ID, trialcredit.Translation, true); err != trialcredit.ErrNotOffered {
		t.Errorf("turn on a translation credit that is not offered: err = %v", err)
	}

	// Translation alone on in one organization: the report tells the two
	// switches apart.
	if _, err := credit.SetOn(ctx, absent.ID, owner.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	// Spend on both budgets of another: the report sends each, and their sum.
	for _, u := range []trialcredit.Use{trialcredit.Assistant, trialcredit.Translation} {
		if _, err := credit.SetOn(ctx, own.ID, owner.ID, u, true); err != nil {
			t.Fatal(err)
		}
	}
	credit.Count(ctx, own.ID, trialcredit.Assistant, 1_000_000, 0)
	credit.Count(ctx, own.ID, trialcredit.Translation, 100_000, 0)
	report, err := svc.Report(ctx, "OpenLoc", "ops@example.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	row := func(id int64) *storeapi.ReportOrganization {
		t.Helper()
		for i, o := range report.Organizations {
			if o.ID == strconv.FormatInt(id, 10) {
				return &report.Organizations[i]
			}
		}
		t.Fatalf("organization %d is not in the report", id)
		return nil
	}
	if alone := row(absent.ID); alone.AICreditOn || !alone.AICreditTranslationOn {
		t.Errorf("translation alone: %+v", alone)
	}
	got := row(own.ID)
	if got.AICreditAssistantSpentCents != 300 || got.AICreditTranslationSpentCents != 30 ||
		got.AICreditSpentCents != 330 || !got.AICreditOn || !got.AICreditTranslationOn {
		t.Fatalf("report: %+v", got)
	}
}
