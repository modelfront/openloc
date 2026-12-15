package main

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The reverse TM demo lands in the second org, once, and its project uses
// its en→de TM in the reverse pair.
func TestHealReverseTMDemo_SeedsOnceWithAReversedTM(t *testing.T) {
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

	healReverseTMDemo(ctx, q, pool, userID)
	healReverseTMDemo(ctx, q, pool, userID)

	if got := projectsNamed(t, q, acme.ID, reverseTMDemoProjectName); got != 1 {
		t.Fatalf("Acme has %d %q projects after two runs, want 1", got, reverseTMDemoProjectName)
	}
	if got := projectsNamed(t, q, mainTenantID, reverseTMDemoProjectName); got != 0 {
		t.Errorf("main org has %d %q projects, want 0", got, reverseTMDemoProjectName)
	}
	projects, err := q.ListProjects(ctx, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if p.Name != reverseTMDemoProjectName {
			continue
		}
		tms, err := q.LookupSettingsTMs(ctx, db.LookupSettingsTMsParams{SettingsProfileID: p.SettingsProfileID, SourceLanguage: "de", TargetLanguage: "en"})
		if err != nil {
			t.Fatal(err)
		}
		if len(tms) != 1 || tms[0].TmName != reverseTMDemoTMName || !tms[0].Reversed {
			t.Errorf("demo project TMs = %+v, want the en→de demo TM, reversed", tms)
		}
	}
}
