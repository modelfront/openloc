package main

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The right-to-left demo lands in the second org, once, with an Arabic and a
// Hebrew job whose rows hold the demo's translations: the Latin-led one, the
// tagged ones with their tags, and an empty row.
func TestHealRTLDemo_SeedsOnceWithArabicAndHebrewJobs(t *testing.T) {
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

	healRTLDemo(ctx, q, pool, userID)
	healRTLDemo(ctx, q, pool, userID)

	if got := projectsNamed(t, q, acme.ID, rtlDemoProjectName); got != 1 {
		t.Fatalf("Acme has %d %q projects after two runs, want 1", got, rtlDemoProjectName)
	}
	if got := projectsNamed(t, q, mainTenantID, rtlDemoProjectName); got != 0 {
		t.Errorf("main org has %d %q projects, want 0", got, rtlDemoProjectName)
	}

	for _, lang := range rtlDemoTargets {
		rows, err := pool.Query(ctx, `
			SELECT coalesce(t.active_text, ''), coalesce(t.active_rich_text, ''), s.source_rich_text IS NOT NULL
			FROM segments s
			JOIN files f ON f.id = s.file_id
			JOIN projects p ON p.id = f.project_id
			JOIN jobs j ON j.file_id = f.id AND j.target_language = $3 AND j.current_step_id IS NOT NULL
			JOIN translations t ON t.segment_id = s.id AND t.target_language = $3
			WHERE p.tenant_id = $1 AND p.name = $2
			ORDER BY s.position`, acme.ID, rtlDemoProjectName, lang)
		if err != nil {
			t.Fatal(err)
		}
		var got []rtlDemoTarget
		var tagged []bool
		for rows.Next() {
			var r rtlDemoTarget
			var sourceTagged bool
			if err := rows.Scan(&r.text, &r.richText, &sourceTagged); err != nil {
				t.Fatal(err)
			}
			got = append(got, r)
			tagged = append(tagged, sourceTagged)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}

		want := rtlDemoTranslations[lang]
		if len(got) != len(want) {
			t.Fatalf("%s: %d rows in a started job, want %d: %+v", lang, len(got), len(want), got)
		}
		for i, w := range want {
			if got[i] != w {
				t.Errorf("%s row %d = %+v, want %+v", lang, i, got[i], w)
			}
			// A tagged translation sits on a tagged source, so its chips pair up.
			if (w.richText != "") != tagged[i] {
				t.Errorf("%s row %d: translation tagged %v, source tagged %v", lang, i, w.richText != "", tagged[i])
			}
		}
	}
}
