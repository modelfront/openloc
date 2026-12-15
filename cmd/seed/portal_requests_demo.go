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
	"openloc/internal/pipeline"
	"openloc/internal/project"
	"openloc/internal/seedid"
)

// The states a demo request or project is left in. stateDone, stateRunning,
// stateEditing and stateFailed are what the Portal shows on Recent projects;
// stateHuman waits for a person at its first human step; stateDraft is
// stored with no languages (a portal draft) or not started (an app draft).
const (
	stateDone    = "done"
	stateRunning = "running"
	stateEditing = "editing"
	stateFailed  = "failed"
	stateHuman   = "human"
	stateDraft   = "draft"
)

// requestDemo is one demo project: a portal request when via is portal.
// tm marks the first segment of each file as filled from the TM, so the
// request has a TM share. department adds a Department value to the
// template's labels.
type requestDemo struct {
	owner, name, template, via, state string
	targets                           []string
	files                             []string
	tm                                bool
	department                        string
}

var requestsDemo = []requestDemo{
	// Rita, a customer with human rights: one request per state.
	{owner: seedid.CustomerEmail, name: "price-list.txt", template: portalTemplateName, via: project.CreatedViaPortal, state: stateDone,
		targets: []string{"de"}, files: []string{"price-list.txt"}, tm: true},
	{owner: seedid.CustomerEmail, name: "Spring campaign", template: portalTemplateName, via: project.CreatedViaPortal, state: stateDone,
		targets: []string{"de", "fr"}, files: []string{"banner.txt", "landing-page.txt", "social-posts.txt"}},
	// The name the portal gives eight files: as many names as fit in 60
	// characters, then how many more.
	{owner: seedid.CustomerEmail, name: "faq.txt, terms.txt, pricing.txt, shipping.txt, returns.txt + 3 more", template: portalTemplateName,
		via: project.CreatedViaPortal, state: stateRunning, targets: []string{"de"},
		files: []string{"faq.txt", "terms.txt", "pricing.txt", "shipping.txt", "returns.txt", "warranty.txt", "privacy.txt", "careers.txt"}},
	{owner: seedid.CustomerEmail, name: "onboarding.txt", template: portalTemplateName, via: project.CreatedViaPortal, state: stateEditing,
		targets: []string{"de", "fr"}, files: []string{"onboarding.txt"}},
	{owner: seedid.CustomerEmail, name: "catalog.txt", template: portalTemplateName, via: project.CreatedViaPortal, state: stateFailed,
		targets: []string{"es", "fr"}, files: []string{"catalog.txt"}},
	{owner: seedid.CustomerEmail, name: "contract.txt", template: "Portal · Legal (human)", via: project.CreatedViaPortal, state: stateHuman,
		targets: []string{"de"}, files: []string{"contract.txt"}},
	// Another customer, and the owner's own portal requests.
	{owner: "theo@travel.example.com", name: "itinerary.txt", template: portalTemplateName, via: project.CreatedViaPortal, state: stateDone,
		targets: []string{"fr"}, files: []string{"itinerary.txt"}},
	{owner: seedid.OwnerEmail, name: "newsletter.txt", template: portalTemplateName, via: project.CreatedViaPortal, state: stateDone,
		targets: []string{"de", "fr", "es"}, files: []string{"newsletter.txt"}, tm: true},
	{owner: seedid.OwnerEmail, name: "press-release.txt", template: portalTemplateName, via: project.CreatedViaPortal, state: stateFailed,
		targets: []string{"fr"}, files: []string{"press-release.txt"}},
	// A customer's portal draft: files waiting for their languages.
	{owner: draftCustomerEmail, name: "draft-notes.txt", template: "Portal · Documents (AI)", via: project.CreatedViaPortal, state: stateDraft,
		files: []string{"draft-notes.txt"}},
	// A project manager's projects from the Projects page: a draft, and one
	// at its human steps, with a label of the org's own.
	{owner: seedid.ProjectManagerEmail, name: "Website relaunch", template: "Portal · Legal (human)", via: project.CreatedViaApp, state: stateDraft,
		targets: []string{"de"}, department: "Marketing"},
	{owner: seedid.ProjectManagerEmail, name: "Annual report", template: "Portal · Marketing (AI + review)", via: project.CreatedViaApp, state: stateHuman,
		targets: []string{"de", "fr"}, files: []string{"annual-report.txt"}},
}

// requestDemoText is the text of each demo file, three segments.
const requestDemoText = "Thank you for choosing our garden furniture.\n\nEvery chair folds flat and fits in a car.\n\nOur team answers questions within one day."

// healRequestsDemo creates the demo projects that are missing, adds the
// files a run left out, and puts each in its state again. Runs after
// healPortalSetupsDemo and seedPeopleDemo.
func healRequestsDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, cfg config.Config, tenantID int64) {
	storage, err := seedStorage(ctx, cfg)
	if err != nil {
		log.Printf("⚠ Portal demo requests skipped, no file storage: %v", err)
		return
	}
	ingester := file.NewHandler(q, pool, storage, nil)
	done := 0
	for _, d := range requestsDemo {
		if err := healRequestDemo(ctx, q, pool, ingester, tenantID, d); err != nil {
			log.Printf("⚠ Demo project %q: %v", d.name, err)
			continue
		}
		done++
	}
	log.Printf("✓ Portal and project states demo: %d of %d projects", done, len(requestsDemo))
}

func healRequestDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, ingester *file.Handler, tenantID int64, d requestDemo) error {
	user, err := q.GetUserByEmail(ctx, d.owner)
	if err != nil {
		return fmt.Errorf("no seed user %s: %w", d.owner, err)
	}
	tmpl, ok, err := templateByName(ctx, q, tenantID, d.template)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no template %q", d.template)
	}
	var projectID int64
	err = pool.QueryRow(ctx, `SELECT id FROM projects WHERE tenant_id = $1 AND name = $2 AND created_by = $3 AND deleted_at IS NULL ORDER BY id LIMIT 1`,
		tenantID, d.name, user.ID).Scan(&projectID)
	var p db.Project
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		p, err = createRequestDemo(ctx, q, pool, tenantID, user.ID, tmpl.ID, d)
	case err == nil:
		p, err = q.GetProject(ctx, db.GetProjectParams{ID: projectID, TenantID: tenantID})
	}
	if err != nil {
		return err
	}
	if err := addMissingFiles(ctx, pool, ingester, tenantID, user.ID, p, d.files); err != nil {
		return err
	}
	return setRequestState(ctx, pool, tenantID, p.ID, d)
}

// createRequestDemo makes the project from its template, with the
// template's labels and the extra Department value.
func createRequestDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, tenantID, userID, templateID int64, d requestDemo) (db.Project, error) {
	picks, err := q.ListTemplateLabels(ctx, db.ListTemplateLabelsParams{TemplateID: templateID, TenantID: tenantID})
	if err != nil {
		return db.Project{}, fmt.Errorf("template labels: %w", err)
	}
	var values []int64
	for _, l := range picks {
		values = append(values, l.LabelValueID)
	}
	if d.department != "" {
		extra, err := demoLabelValues(ctx, q, pool, tenantID, "", "", d.department)
		if err != nil {
			return db.Project{}, err
		}
		values = append(values, extra[0].LabelValueID)
	}
	params := project.CreateParams{Name: d.name, SourceLanguage: "en", TargetLanguages: d.targets, CreatedVia: d.via, LabelValueIDs: values}
	if d.state == stateDraft {
		params.Status = string(db.ProjectStatusDraft)
	}
	p, err := project.CreateWithTemplate(ctx, pool, q, tenantID, userID, params, templateID)
	if err != nil {
		return db.Project{}, fmt.Errorf("create: %w", err)
	}
	return p, nil
}

// addMissingFiles uploads the demo files the project does not have yet, as
// its creator. A finished project is reopened first; setRequestState sets
// its status again after.
func addMissingFiles(ctx context.Context, pool *pgxpool.Pool, ingester *file.Handler, tenantID, userID int64, p db.Project, names []string) error {
	have := map[string]bool{}
	rows, err := pool.Query(ctx, `SELECT name FROM files WHERE project_id = $1`, p.ID)
	if err != nil {
		return fmt.Errorf("list files: %w", err)
	}
	existing, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("list files: %w", err)
	}
	for _, n := range existing {
		have[n] = true
	}
	ownerCtx := auth.WithClaims(ctx, &auth.Claims{TenantID: tenantID, UserID: userID, Role: auth.RoleOwner})
	for _, name := range names {
		if have[name] {
			continue
		}
		if p.Status == db.ProjectStatusCompleted {
			if _, err := pool.Exec(ctx, `UPDATE projects SET status = 'in_progress' WHERE id = $1 AND tenant_id = $2`, p.ID, tenantID); err != nil {
				return fmt.Errorf("reopen: %w", err)
			}
			p.Status = db.ProjectStatusInProgress
		}
		if _, err := ingester.Ingest(ownerCtx, p, name, []byte(requestDemoText), file.IngestOptions{}); err != nil {
			return fmt.Errorf("add %s: %w", name, err)
		}
	}
	return nil
}

// demoFailure is the reason a failed demo language shows, as the MT step
// words it.
const demoFailure = "Machine translation failed: the engine did not answer in time."

// setRequestState puts the project's translations, jobs and status in the
// demo state, in one transaction. A failed or edited request has its other
// languages done; only its last job fails or its first is reopened.
func setRequestState(ctx context.Context, pool *pgxpool.Pool, tenantID, projectID int64, d requestDemo) error {
	if d.state == stateDraft {
		return nil
	}
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		translationStatus, origin := "approved", "mt"
		switch d.state {
		case stateRunning:
			translationStatus = ""
		case stateHuman:
			translationStatus = "needs_review"
		}
		if translationStatus != "" {
			if _, err := tx.Exec(ctx, `
				UPDATE translations t
				SET active_text = '[' || t.target_language || '] ' || s.source_text, status = $2::translation_status,
				    origin = CASE WHEN first.id IS NOT NULL THEN 'tm' ELSE $4 END::translation_origin,
				    tm_match_percent = CASE WHEN first.id IS NOT NULL THEN 100 END
				FROM segments s
				JOIN files f ON f.id = s.file_id
				LEFT JOIN LATERAL (
					SELECT s1.id FROM segments s1 WHERE $3 AND s1.file_id = s.file_id ORDER BY s1.position, s1.sub_position LIMIT 1
				) first ON first.id = s.id
				WHERE s.id = t.segment_id AND f.project_id = $1`,
				projectID, translationStatus, d.tm, origin); err != nil {
				return fmt.Errorf("translations: %w", err)
			}
		}
		jobStatus, step := "completed", ""
		projectStatus := db.ProjectStatusCompleted
		switch d.state {
		case stateRunning:
			jobStatus, step, projectStatus = "in_progress", "MT: 1 / 3 segments", db.ProjectStatusInProgress
		case stateHuman:
			jobStatus, step, projectStatus = "in_progress", "Pipeline complete", db.ProjectStatusInProgress
		case stateEditing, stateFailed:
			projectStatus = db.ProjectStatusInProgress
		}
		if _, err := tx.Exec(ctx, `
			UPDATE jobs j SET status = $2, current_step = $3, error_message = NULL, mt_skip_reason = NULL,
			    translated_count = CASE WHEN $2 = 'in_progress' AND $3 LIKE 'MT:%' THEN 1 END,
			    total_count = CASE WHEN $2 = 'in_progress' AND $3 LIKE 'MT:%' THEN 3 END
			FROM files f WHERE f.id = j.file_id AND f.project_id = $1`,
			projectID, jobStatus, step); err != nil {
			return fmt.Errorf("jobs: %w", err)
		}
		switch d.state {
		case stateHuman:
			// The seed runs no AI worker, so the automated steps before the
			// first human one are marked done here, and each job waits there.
			// Done first: a job may hold only one step in progress.
			for _, set := range []struct{ status, where string }{
				{"completed", "s.step_order < s.first_human"},
				{"in_progress", "s.step_order = s.first_human"},
			} {
				if _, err := tx.Exec(ctx, `
					WITH steps AS (
						SELECT a.id, ws.step_order,
						       min(ws.step_order) FILTER (WHERE ws.step_type = 'human') OVER (PARTITION BY a.job_id) AS first_human
						FROM job_step_assignments a
						JOIN workflow_steps ws ON ws.id = a.workflow_step_id
						JOIN jobs j ON j.id = a.job_id
						JOIN files f ON f.id = j.file_id
						WHERE f.project_id = $1
					)
					UPDATE job_step_assignments a
					SET status = $2, started_at = coalesce(a.started_at, now()),
					    completed_at = CASE WHEN $2 = 'completed' THEN coalesce(a.completed_at, now()) END
					FROM steps s
					WHERE s.id = a.id AND `+set.where, projectID, set.status); err != nil {
					return fmt.Errorf("open the human step: %w", err)
				}
			}
			if _, err := tx.Exec(ctx, `
				UPDATE jobs j SET current_step_id = a.id
				FROM files f, job_step_assignments a, workflow_steps ws
				WHERE f.id = j.file_id AND f.project_id = $1 AND a.job_id = j.id AND ws.id = a.workflow_step_id
				  AND ws.step_type = 'human' AND a.status = 'in_progress'`, projectID); err != nil {
				return fmt.Errorf("point jobs at the human step: %w", err)
			}
		case stateEditing:
			if _, err := tx.Exec(ctx, `
				UPDATE jobs SET status = 'in_progress', current_step = $2
				WHERE id = (SELECT min(j.id) FROM jobs j JOIN files f ON f.id = j.file_id WHERE f.project_id = $1)`,
				projectID, pipeline.ReopenedStepLabel); err != nil {
				return fmt.Errorf("reopen a job: %w", err)
			}
		case stateFailed:
			if _, err := tx.Exec(ctx, `
				UPDATE jobs SET status = 'failed', current_step = 'MT: 1 / 3 segments', error_message = $2
				WHERE id = (SELECT max(j.id) FROM jobs j JOIN files f ON f.id = j.file_id WHERE f.project_id = $1)`,
				projectID, demoFailure); err != nil {
				return fmt.Errorf("fail a job: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE projects SET status = $3 WHERE id = $1 AND tenant_id = $2`,
			projectID, tenantID, projectStatus); err != nil {
			return fmt.Errorf("project status: %w", err)
		}
		return nil
	})
}
