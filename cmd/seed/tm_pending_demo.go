package main

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
)

// The pending TM demo: entries a person confirmed in the Demo Project whose
// jobs are not completed yet. Only the Demo Project is offered them, marked
// Pending in the editor's match panel and concordance; the TM browser lists
// them under its Pending filter, linked to the project.
var pendingTMDemo = []struct{ lang, source, target string }{
	{"es", "Please contact our support team.", "Póngase en contacto con nuestro equipo de soporte."},
	{"es", "Our team is available.", "Nuestro equipo está disponible."},
	{"fr", "Please contact our support team.", "Veuillez contacter notre équipe d'assistance."},
	{"de", "Please contact our support team.", "Bitte wenden Sie sich an unser Support-Team."},
}

func healPendingTMDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID int64) {
	project, ok := findDemoProject(ctx, q, tenantID)
	if !ok {
		log.Printf("⚠ Skipping pending TM demo — %q not found", demoProjectName)
		return
	}
	// The seed linguist confirmed them, so the TM browser names a creator.
	by := auth.UserLabel(seedid.LinguistName, seedid.LinguistEmail)
	written := 0
	for _, e := range pendingTMDemo {
		tmIDs, err := q.LookupSettingsWriteTMs(ctx, db.LookupSettingsWriteTMsParams{
			SettingsProfileID: project.SettingsProfileID, SourceLanguage: project.SourceLanguage, TargetLanguage: e.lang,
		})
		if err != nil {
			log.Printf("⚠ Pending TM demo: write TMs for %s: %v", e.lang, err)
			return
		}
		for _, tmID := range tmIDs {
			tag, err := pool.Exec(ctx, `
				INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
				                                source_hash, target_hash, created_by, updated_by, tu_id, status, project_id, origin)
				VALUES ($1, $2, $3, $4, $5, md5($4), md5($5), $7, $7, '', 'pending', $6, 'editor')
				ON CONFLICT DO NOTHING`,
				tmID, project.SourceLanguage, e.lang, e.source, e.target, project.ID, by)
			if err != nil {
				log.Printf("⚠ Pending TM demo: %q: %v", e.source, err)
				return
			}
			written += int(tag.RowsAffected())
		}
	}
	log.Printf("✓ Pending TM entries: %d for %q", written, demoProjectName)
}
