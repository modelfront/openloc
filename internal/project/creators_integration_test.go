package project_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The "Created by" options are searched and capped on the server: q matches
// name or email, limit caps the page, and the caller and the selected creator
// stay first whatever q says. A member who created nothing, and another
// tenant's creator, never show up.
func TestIntegrationProjectCreatorsSearchAndLimit(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TestCorp")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@test.com", "pass", "owner")
	other := testutil.SeedTenant(t, q, "OtherCorp")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "other@test.com", "pass", "owner")

	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	user := func(email, name string) int64 {
		t.Helper()
		u := testutil.SeedUserWithRole(t, q, tenant.ID, email, "pass", "requester")
		exec(`UPDATE users SET name = $2 WHERE id = $1`, u.ID, name)
		return u.ID
	}
	created := func(by, tenantID int64) {
		t.Helper()
		id, _ := createProject(t, q, router, map[string]any{
			"name": fmt.Sprintf("By %d", by), "source_language": "en", "target_languages": []string{"de"}, "status": "draft",
		}, owner.ID, tenant.ID)
		exec(`UPDATE projects SET created_by = $2, tenant_id = $3 WHERE id = $1`, id, by, tenantID)
	}
	exec(`UPDATE users SET name = 'Owner' WHERE id = $1`, owner.ID)
	alice := user("alice@test.com", "Alice")
	bob := user("bob@example.com", "Bob")
	carol := user("carol@test.com", "Carol")
	idle := user("bobby@test.com", "Bobby") // a customer who never sent a request
	for _, by := range []int64{owner.ID, alice, bob, carol} {
		created(by, tenant.ID)
	}
	created(otherOwner.ID, other.ID)

	ids := func(query string) []int64 {
		t.Helper()
		rec := testutil.DoRequest(t, router, "GET", "/api/projects/creators"+query, nil, owner.ID, tenant.ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var page struct {
			Data []struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &page)
		out := make([]int64, 0, len(page.Data))
		for _, c := range page.Data {
			out = append(out, c.ID)
		}
		return out
	}

	for _, tc := range []struct {
		query string
		want  []int64
	}{
		{"", []int64{owner.ID, alice, bob, carol}},
		{"?limit=2", []int64{owner.ID, alice}},
		{"?q=BOB", []int64{owner.ID, bob}},
		{"?q=example.com", []int64{owner.ID, bob}},
		{"?q=nobody", []int64{owner.ID}},
		{fmt.Sprintf("?q=bob&selected=%d", carol), []int64{carol, owner.ID, bob}},
		{fmt.Sprintf("?limit=1&selected=%d", carol), []int64{carol}},
		{fmt.Sprintf("?selected=%d", idle), []int64{owner.ID, alice, bob, carol}},
		{fmt.Sprintf("?selected=%d", otherOwner.ID), []int64{owner.ID, alice, bob, carol}},
	} {
		if got := ids(tc.query); !slices.Equal(got, tc.want) {
			t.Errorf("GET /api/projects/creators%s: got %v, want %v", tc.query, got, tc.want)
		}
	}

	rec := testutil.DoRequest(t, router, "GET", "/api/projects/creators?selected=x", nil, owner.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}
