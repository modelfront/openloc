package main

import (
	"context"
	"log"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/tmx"
	"openloc/internal/translationmemory"
)

// healTMImport gives the first TM one finished import with a unit left out
// for every reason, so its Import history has a breakdown and a report to
// look at.
func healTMImport(ctx context.Context, q *db.Queries, tenantID int64) {
	tms, err := q.ListTMCollections(ctx, tenantID)
	if err != nil || len(tms) == 0 {
		log.Printf("⚠ Could not check TMs for the import history: %v", err)
		return
	}
	tmID := tms[0].ID
	imports, err := q.ListTMImports(ctx, tmID)
	if err != nil {
		log.Printf("⚠ Could not check TM imports: %v", err)
		return
	}
	if len(imports) > 0 {
		log.Println("✓ TM import history already seeded")
		return
	}

	left := []struct {
		pos                            int32
		unit, reason, status, src, tgt string
	}{
		{3, "3", translationmemory.SkipDuplicateInTM, "", "Welcome back!", "¡Bienvenido de nuevo!"},
		{5, "5", translationmemory.SkipNotConfirmed, "Edited", "Your trial ends soon.", "Su prueba termina pronto."},
		{6, "6", translationmemory.SkipNotConfirmed, "Edited", "Upgrade your plan.", "Mejore su plan."},
		{8, "8", translationmemory.SkipDuplicateInFile, "", "Sign in", "Iniciar sesión"},
		{11, "11", translationmemory.SkipLocked, "", "Acme Cloud", "Acme Cloud"},
		{12, "12", translationmemory.SkipNoTranslation, "", "Release notes", ""},
	}
	bd := translationmemory.ImportBreakdown{
		DuplicateInTM: 1, DuplicateInFile: 1,
		NotConfirmed: 2, NotConfirmedStatuses: map[string]int32{"Edited": 2},
		Locked: 1, NoTranslation: 1,
		OtherLanguagePairs: map[string]int32{"en|it": 2},
	}
	const total = 12

	imp, err := q.CreateTMImport(ctx, db.CreateTMImportParams{
		TmID: tmID, TenantID: tenantID, FileName: "website-strings.mqxliff", OnConflict: string(translationmemory.ConflictBoth),
	})
	if err != nil {
		log.Printf("⚠ Could not seed the TM import: %v", err)
		return
	}
	units := db.InsertTMImportUnitsParams{ImportID: imp.ID}
	for _, u := range left {
		units.Positions = append(units.Positions, u.pos)
		units.UnitIds = append(units.UnitIds, u.unit)
		units.Reasons = append(units.Reasons, u.reason)
		units.FileStatuses = append(units.FileStatuses, u.status)
		units.SourceLanguages = append(units.SourceLanguages, "en")
		units.TargetLanguages = append(units.TargetLanguages, "es")
		units.SourceTexts = append(units.SourceTexts, u.src)
		units.TargetTexts = append(units.TargetTexts, u.tgt)
		units.SourceRichTexts = append(units.SourceRichTexts, "")
		units.TargetRichTexts = append(units.TargetRichTexts, "")
	}
	if err := q.InsertTMImportUnits(ctx, units); err != nil {
		log.Printf("⚠ Could not seed the TM import's report: %v", err)
		return
	}
	if err := q.UpdateTMImportProgress(ctx, db.UpdateTMImportProgressParams{
		ID: imp.ID, Status: "completed", TotalUnits: total,
		Imported: total - bd.Skipped(), Skipped: bd.Skipped(), Breakdown: bd.Raw(),
	}); err != nil {
		log.Printf("⚠ Could not finish the seeded TM import: %v", err)
		return
	}
	log.Printf("✓ TM import history seeded: %s (%d of %d units imported)", imp.FileName, total-bd.Skipped(), total)
}

// conflictDemoFile names the seeded import that held conflicts for review.
const conflictDemoFile = "vendor-update.tmx"

// healTMConflicts gives the first TM an import that held two units for
// review, so Review conflicts has rows to decide: each a seeded entry's
// source with another translation.
func healTMConflicts(ctx context.Context, q *db.Queries, tenantID int64) {
	tms, err := q.ListTMCollections(ctx, tenantID)
	if err != nil || len(tms) == 0 {
		log.Printf("⚠ Could not check TMs for the held conflicts: %v", err)
		return
	}
	tmID := tms[0].ID
	imports, err := q.ListTMImports(ctx, tmID)
	if err != nil {
		log.Printf("⚠ Could not check TM imports: %v", err)
		return
	}
	for _, imp := range imports {
		if imp.FileName == conflictDemoFile {
			log.Println("✓ TM held conflicts already seeded")
			return
		}
	}
	imp, err := q.CreateTMImport(ctx, db.CreateTMImportParams{
		TmID: tmID, TenantID: tenantID, FileName: conflictDemoFile, OnConflict: string(translationmemory.ConflictReview),
	})
	if err != nil {
		log.Printf("⚠ Could not seed the conflict import: %v", err)
		return
	}
	held, err := translationmemory.HoldConflicts(ctx, q, tenantID, tmID, imp.ID, []tmx.Entry{
		{SourceLang: "en", TargetLang: "es", SourceText: "Reset your password.", TargetText: "Restablece tu contraseña.",
			ChangeUser: "vendor", ChangeDate: "20261201T090000Z"},
		{SourceLang: "en", TargetLang: "es", SourceText: "Enter your email address.", TargetText: "Escribe tu correo electrónico.",
			ChangeUser: "vendor", ChangeDate: "20261201T090000Z"},
	})
	if err != nil {
		log.Printf("⚠ Could not hold the seeded conflicts: %v", err)
		return
	}
	n := int32(held)
	bd := translationmemory.ImportBreakdown{HeldForReview: n}
	if err := q.UpdateTMImportProgress(ctx, db.UpdateTMImportProgressParams{
		ID: imp.ID, Status: "completed", TotalUnits: n, Imported: 0, Skipped: n, Breakdown: bd.Raw(),
	}); err != nil {
		log.Printf("⚠ Could not finish the seeded conflict import: %v", err)
		return
	}
	log.Printf("✓ TM held conflicts seeded: %s (%d to review)", conflictDemoFile, held)
}
