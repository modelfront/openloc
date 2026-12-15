package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/project"
	"openloc/internal/seedid"
)

// platformDemo is one finished Raw MT project per place a project can come
// from other than the Projects page, so the list's Platform, Workflow and
// Created by filters have something to show. The portal one is the
// customer's, so their Portal opens on a finished request they can download.
var platformDemo = []struct{ name, via, email string }{
	{"Portal · brochure.txt", project.CreatedViaPortal, seedid.CustomerEmail},
	{"API · nightly export", project.CreatedViaAPI, seedid.OwnerEmail},
	{"MCP · assistant request", project.CreatedViaMCP, seedid.OwnerEmail},
	{"Integration · website strings", project.CreatedViaIntegration, seedid.OwnerEmail},
}

// platformDemoText is each demo project's one file, and its translations.
const platformDemoText = "Our new garden chair folds flat in seconds."

var platformDemoTranslations = map[string]string{
	"de": "Unser neuer Gartenstuhl lässt sich in Sekunden flach zusammenklappen.",
	"fr": "Notre nouvelle chaise de jardin se plie à plat en quelques secondes.",
}

// healPlatformProjects creates the platform demo projects that are missing,
// from the portal's Raw MT template, each with one translated file. Runs
// after healPortal.
func healPlatformProjects(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, cfg config.Config, tenantID int64) {
	tmpl, ok, err := templateByName(ctx, q, tenantID, portalTemplateName)
	if err != nil {
		log.Printf("⚠ %v", err)
		return
	}
	templateID := tmpl.ID
	if !ok {
		log.Printf("  ⚠ No %q template; no platform demo projects", portalTemplateName)
		return
	}
	storage, err := seedStorage(ctx, cfg)
	if err != nil {
		log.Printf("⚠ Platform demo projects skipped, no file storage: %v", err)
		return
	}
	for _, d := range platformDemo {
		// A demo project that is not finished yet (an older seed, or a run
		// that failed half way) is finished now rather than skipped.
		var projectID, fileID int64
		var status string
		err := pool.QueryRow(ctx, `
			SELECT p.id, p.status, COALESCE((SELECT min(f.id) FROM files f WHERE f.project_id = p.id), 0)
			FROM projects p WHERE p.tenant_id = $1 AND p.name = $2 AND p.deleted_at IS NULL
			ORDER BY p.id LIMIT 1`,
			tenantID, d.name).Scan(&projectID, &status, &fileID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			log.Printf("⚠ Could not look up %q: %v", d.name, err)
			return
		}
		if status == "completed" {
			continue
		}
		user, err := q.GetUserByEmail(ctx, d.email)
		if err != nil {
			log.Printf("⚠ No seed user %s for %q: %v", d.email, d.name, err)
			continue
		}
		var p db.Project
		if projectID != 0 {
			p, err = q.GetProject(ctx, db.GetProjectParams{ID: projectID, TenantID: tenantID})
		} else {
			p, err = project.CreateWithTemplate(ctx, pool, q, tenantID, user.ID, project.CreateParams{
				Name: d.name, SourceLanguage: "en", TargetLanguages: []string{"de", "fr"}, CreatedVia: d.via,
			}, templateID)
		}
		if err != nil {
			log.Printf("⚠ Could not create %q: %v", d.name, err)
			continue
		}
		if fileID == 0 {
			ownerCtx := auth.WithClaims(ctx, &auth.Claims{TenantID: tenantID, UserID: user.ID, Role: "owner"})
			res, err := file.NewHandler(q, pool, storage, nil).Ingest(ownerCtx, p, "brochure.txt", []byte(platformDemoText), file.IngestOptions{})
			if err != nil {
				log.Printf("⚠ Could not add the file of %q: %v", d.name, err)
				continue
			}
			fileID = res.File.ID
		}
		if err := finishPlatformProject(ctx, pool, tenantID, p.ID, fileID); err != nil {
			log.Printf("⚠ Could not finish %q: %v", d.name, err)
			continue
		}
		log.Printf("  ✓ Platform demo project %q (%s)", d.name, d.via)
	}
}

// seedStorage is the file storage the seed uploads its demo files to, its
// bucket made when missing.
func seedStorage(ctx context.Context, cfg config.Config) (*file.Storage, error) {
	storage := file.NewStorage(cfg.S3Endpoint, cfg.S3AccessKey, cfg.S3SecretKey, cfg.S3Bucket)
	if err := storage.EnsureBucket(ctx); err != nil {
		return nil, err
	}
	return storage, nil
}

// finishPlatformProject fills in the file's translations and marks its jobs
// and the project finished, in one transaction. Safe to run again.
func finishPlatformProject(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID, fileID int64) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		for lang, text := range platformDemoTranslations {
			if _, err := tx.Exec(ctx, `
				UPDATE translations t SET active_text = $1, status = 'approved'
				FROM segments s
				WHERE s.id = t.segment_id AND s.file_id = $2 AND t.target_language = $3`,
				text, fileID, lang); err != nil {
				return fmt.Errorf("translation %s: %w", lang, err)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE jobs SET status = 'completed' WHERE file_id = $1`, fileID); err != nil {
			return fmt.Errorf("complete jobs: %w", err)
		}
		if _, err := tx.Exec(ctx, `UPDATE projects SET status = 'completed' WHERE id = $1 AND tenant_id = $2`, projectID, tenantID); err != nil {
			return fmt.Errorf("complete project: %w", err)
		}
		return nil
	})
}
