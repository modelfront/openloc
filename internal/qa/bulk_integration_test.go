package qa_test

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// storedRules maps check type to "on/<severity>" or "off/<severity>",
// straight from the database.
func storedRules(t *testing.T, q db.Querier, profileID int64) map[string]string {
	t.Helper()
	rules, err := q.ListQARules(context.Background(), profileID)
	if err != nil {
		t.Fatalf("ListQARules: %v", err)
	}
	out := map[string]string{}
	for _, r := range rules {
		state := "off"
		if r.Enabled {
			state = "on"
		}
		out[r.CheckType] = state + "/" + r.Severity
	}
	return out
}

// PUT /rules writes a group of rules in one transaction: all of them, or,
// when one is invalid, none. Another org's profile id gets 404 and no write.
func TestIntegrationQAProfile_UpsertRules(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	ownerUser, owner := testutil.RegisterUser(t, q, "qabulk-owner")
	otherUser, other := testutil.RegisterUser(t, q, "qabulk-other")
	profile, err := q.CreateQAProfile(ctx, db.CreateQAProfileParams{TenantID: owner, Name: "Group actions"})
	if err != nil {
		t.Fatalf("CreateQAProfile: %v", err)
	}
	if _, err := q.UpsertQARule(ctx, db.UpsertQARuleParams{
		ProfileID: profile.ID, CheckType: "punctuation", Enabled: true, Severity: "warning", Config: []byte("{}"),
	}); err != nil {
		t.Fatalf("UpsertQARule: %v", err)
	}
	linguist := testutil.SeedUserWithRole(t, q, owner, "qabulk-ling@test.com", "pass", "linguist")
	path := fmt.Sprintf("/api/qa-profiles/%d/rules", profile.ID)
	before := map[string]string{"punctuation": "on/warning"}

	t.Run("another org gets 404 and writes nothing", func(t *testing.T) {
		body := map[string]any{"rules": []map[string]any{{"check_type": "punctuation", "enabled": false, "severity": "info"}}}
		rec := testutil.DoRequest(t, router, http.MethodPut, path, body, otherUser, other)
		testutil.AssertStatus(t, rec, http.StatusNotFound)
		if got := storedRules(t, q, profile.ID); !maps.Equal(got, before) {
			t.Fatalf("another org's PUT changed the rules: got %v, want %v", got, before)
		}
	})

	t.Run("a linguist gets 403 and writes nothing", func(t *testing.T) {
		body := map[string]any{"rules": []map[string]any{{"check_type": "punctuation", "enabled": false, "severity": "info"}}}
		rec := testutil.DoRequestWithRole(t, router, http.MethodPut, path, body, linguist.ID, owner, "linguist")
		testutil.AssertStatus(t, rec, http.StatusForbidden)
		if got := storedRules(t, q, profile.ID); !maps.Equal(got, before) {
			t.Fatalf("a linguist's PUT changed the rules: got %v, want %v", got, before)
		}
	})

	t.Run("one invalid rule writes none of the batch", func(t *testing.T) {
		body := map[string]any{"rules": []map[string]any{
			{"check_type": "punctuation", "enabled": false, "severity": "info"},
			{"check_type": "whitespace", "enabled": true, "severity": "loud"},
		}}
		rec := testutil.DoRequest(t, router, http.MethodPut, path, body, ownerUser, owner)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if got := storedRules(t, q, profile.ID); !maps.Equal(got, before) {
			t.Fatalf("a refused batch changed the rules: got %v, want %v", got, before)
		}
	})

	t.Run("the owner's batch writes every rule", func(t *testing.T) {
		body := map[string]any{"rules": []map[string]any{
			{"check_type": "punctuation", "enabled": true, "severity": "error"},
			{"check_type": "whitespace", "enabled": true, "severity": "error"},
		}}
		rec := testutil.DoRequest(t, router, http.MethodPut, path, body, ownerUser, owner)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data []struct {
				CheckType string `json:"check_type"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		if len(resp.Data) != 2 {
			t.Errorf("response: got %d rules, want 2", len(resp.Data))
		}
		want := map[string]string{"punctuation": "on/error", "whitespace": "on/error"}
		if got := storedRules(t, q, profile.ID); !maps.Equal(got, want) {
			t.Errorf("rules = %v, want %v", got, want)
		}
	})
}

// Duplicate copies the profile and every rule into a new profile of the same
// org; the original stays. Another org's profile id gets 404 and no copy.
func TestIntegrationQAProfile_Duplicate(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()

	ownerUser, owner := testutil.RegisterUser(t, q, "qadup-owner")
	otherUser, other := testutil.RegisterUser(t, q, "qadup-other")
	profile, err := q.CreateQAProfile(ctx, db.CreateQAProfileParams{TenantID: owner, Name: "Legal", Description: "Strict"})
	if err != nil {
		t.Fatalf("CreateQAProfile: %v", err)
	}
	for _, p := range []db.UpsertQARuleParams{
		{ProfileID: profile.ID, CheckType: "punctuation", Enabled: true, Severity: "warning", Config: []byte("{}")},
		{ProfileID: profile.ID, CheckType: "empty_target", Enabled: false, Severity: "error", Config: []byte("{}")},
	} {
		if _, err := q.UpsertQARule(ctx, p); err != nil {
			t.Fatalf("UpsertQARule: %v", err)
		}
	}
	path := fmt.Sprintf("/api/qa-profiles/%d/duplicate", profile.ID)

	rec := testutil.DoRequest(t, router, http.MethodPost, path, nil, otherUser, other)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	if list, err := q.ListQAProfiles(ctx, other); err != nil || len(list) != 0 {
		t.Fatalf("another org's duplicate made profiles %v (err %v)", list, err)
	}

	names := []string{"Legal (copy)", "Legal (copy) (2)"}
	for _, want := range names {
		rec = testutil.DoRequest(t, router, http.MethodPost, path, nil, ownerUser, owner)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var resp struct {
			Data struct {
				ID          int64  `json:"id"`
				Name        string `json:"name"`
				Description string `json:"description"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		if resp.Data.Name != want || resp.Data.Description != "Strict" || resp.Data.ID == profile.ID {
			t.Errorf("copy = %+v, want a new profile %q with the description", resp.Data, want)
		}
		if got, orig := storedRules(t, q, resp.Data.ID), storedRules(t, q, profile.ID); !maps.Equal(got, orig) {
			t.Errorf("copy's rules = %v, want the original's %v", got, orig)
		}
	}
}
