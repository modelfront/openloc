package main

import (
	"context"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/inlinetag"
	"openloc/internal/qa"
	"openloc/internal/testutil"
)

// The file context demo lands in the second org, once, and its segments hold
// what the XLIFF parser reads from the file: each unit's key, its notes after
// those of its group, its character limit (none for one given in pixels), and
// the header note as a file note on every segment. Its project runs the length
// limit check as an error, and the draft of the pay button is over its limit.
func TestHealFileContextDemo_SeedsOnceWithTheFilesContext(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	mainTenantID, userID := seedCoreData(ctx, q)
	seedSecondOrg(ctx, q, userID)
	acme, err := q.GetTenantBySlug(ctx, "acme")
	if err != nil {
		t.Fatalf("GetTenantBySlug(acme): %v", err)
	}

	healFileContextDemo(ctx, q, pool, userID)
	healFileContextDemo(ctx, q, pool, userID)

	if got := projectsNamed(t, q, acme.ID, fileContextDemoProjectName); got != 1 {
		t.Fatalf("Acme has %d %q projects after two runs, want 1", got, fileContextDemoProjectName)
	}
	if got := projectsNamed(t, q, mainTenantID, fileContextDemoProjectName); got != 0 {
		t.Errorf("main org has %d %q projects, want 0", got, fileContextDemoProjectName)
	}

	type seg struct {
		key   string
		notes []string
		max   *int32
		file  []string
	}
	rows, err := pool.Query(ctx, `
		SELECT s.string_id, s.notes, s.max_length, s.file_notes
		FROM segments s JOIN files f ON f.id = s.file_id JOIN projects p ON p.id = f.project_id
		JOIN jobs j ON j.file_id = f.id AND j.target_language = 'de'
		WHERE p.tenant_id = $1 AND p.name = $2 AND f.name = $3
		ORDER BY s.position`, acme.ID, fileContextDemoProjectName, fileContextDemoFileName)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []seg
	for rows.Next() {
		var s seg
		if err := rows.Scan(&s.key, &s.notes, &s.max, &s.file); err != nil {
			t.Fatal(err)
		}
		got = append(got, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	limit := func(n int32) *int32 { return &n }
	file := []string{"Checkout flow of the booking site."}
	group := []string{"Shown on the confirmation page after payment."}
	want := []seg{
		{"checkout.pay_button", []string{"Button label on the payment page. The button does not grow."}, limit(12), file},
		{"checkout.title", []string{}, limit(30), file},
		{"checkout.terms", []string{`"Property" is the hotel or apartment, not land.`, "Legal reviewed this text: keep its meaning."}, nil, file},
		{"checkout.badge", group, nil, file},
		{"", group, nil, file},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d segments with a de job, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		g := got[i]
		if g.key != w.key || !slices.Equal(g.notes, w.notes) || !slices.Equal(g.file, w.file) || (g.max == nil) != (w.max == nil) || (g.max != nil && *g.max != *w.max) {
			t.Errorf("segment %d = {%q %q %v %q}, want {%q %q %v %q}", i, g.key, g.notes, deref(g.max), g.file, w.key, w.notes, deref(w.max), w.file)
		}
	}

	var severity string
	if err := pool.QueryRow(ctx, `
		SELECT r.severity FROM projects p
		JOIN settings_profiles sp ON sp.id = p.settings_profile_id
		JOIN qa_rules r ON r.profile_id = sp.qa_profile_id AND r.check_type = $3 AND r.enabled
		WHERE p.tenant_id = $1 AND p.name = $2`, acme.ID, fileContextDemoProjectName, qa.LengthLimitCheckType).Scan(&severity); err != nil {
		t.Fatalf("the demo project's length limit rule: %v", err)
	}
	if severity != "error" {
		t.Errorf("length limit rule severity %q, want error", severity)
	}
	var draft string
	var limit32 int32
	if err := pool.QueryRow(ctx, `
		SELECT t.active_text, s.max_length FROM translations t
		JOIN segments s ON s.id = t.segment_id JOIN files f ON f.id = s.file_id JOIN projects p ON p.id = f.project_id
		WHERE p.tenant_id = $1 AND p.name = $2 AND s.string_id = 'checkout.pay_button'`,
		acme.ID, fileContextDemoProjectName).Scan(&draft, &limit32); err != nil {
		t.Fatalf("the pay button's draft: %v", err)
	}
	if got := inlinetag.Length(draft, ""); got <= int(limit32) {
		t.Errorf("the pay button's draft %q has %d characters, want more than its limit %d", draft, got, limit32)
	}
}

func deref(n *int32) any {
	if n == nil {
		return nil
	}
	return *n
}
