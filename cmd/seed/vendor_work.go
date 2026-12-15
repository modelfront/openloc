package main

import (
	"context"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
)

// seedVendorWork gives the seed vendor org work from its client: one English
// to German task waits for the vendor's answer and another is assigned to its
// linguist (accepted), so the vendor's Projects and Tasks pages and the client's task
// matrix have something to show. Straight to the rows, like the other
// healers; a vendor that already has tasks keeps them, so reseeding is a no-op.
func seedVendorWork(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, clientID, vendorID int64) {
	if vendorID == 0 {
		return
	}
	var held int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_step_assignments WHERE vendor_tenant_id = $1`, vendorID).Scan(&held); err != nil {
		log.Printf("⚠ Failed to count the vendor's tasks: %v", err)
		return
	}
	if held > 0 {
		return
	}
	linguist, err := q.GetUserByEmail(ctx, seedid.VendorLinguistEmail)
	if err != nil {
		log.Printf("⚠ Failed to find the vendor linguist: %v", err)
		return
	}
	// The current step of three English→German jobs a person works: one
	// waiting for the vendor's answer, one with its linguist (due to the
	// client in five days, to the vendor in three), and one its linguist
	// completed, waiting for the vendor to deliver it.
	rows, err := pool.Query(ctx, `
		SELECT jsa.id FROM job_step_assignments jsa
		JOIN jobs j ON j.current_step_id = jsa.id
		JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
		JOIN files f ON f.id = j.file_id
		JOIN projects p ON p.id = f.project_id
		WHERE p.tenant_id = $1 AND p.deleted_at IS NULL AND p.status = 'in_progress'
		  AND p.source_language = 'en' AND j.target_language = 'de'
		  AND jsa.status = 'in_progress' AND ws.step_type IN ('human', 'hybrid')
		ORDER BY jsa.id LIMIT 3`, clientID)
	if err != nil {
		log.Printf("⚠ Failed to find tasks for the vendor: %v", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			log.Printf("⚠ Failed to read a task for the vendor: %v", err)
			return
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		log.Printf("⚠ Failed to find tasks for the vendor: %v", err)
		return
	}
	for i, id := range ids {
		var person *int64
		if i > 0 {
			person = &linguist.ID
		}
		if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = $2 WHERE id = $3`, vendorID, person, id); err != nil {
			log.Printf("⚠ Failed to give a task to the vendor: %v", err)
			return
		}
		if i == 1 {
			if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET deadline = now() + interval '5 days',
				vendor_deadline = now() + interval '3 days' WHERE id = $1`, id); err != nil {
				log.Printf("⚠ Failed to date a vendor task: %v", err)
				return
			}
		}
		if i == 2 {
			if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_ready_at = now(), vendor_ready_by = $1,
				vendor_ready_note = 'Product names stay in English.' WHERE id = $2`, linguist.ID, id); err != nil {
				log.Printf("⚠ Failed to hand in a vendor task: %v", err)
				return
			}
		}
	}
	log.Printf("✓ Vendor work: %d tasks with %s; %s has two, one due to the vendor before the client, one ready to deliver", len(ids), seedid.VendorOrgName, seedid.VendorLinguistName)
}

// vendorAnswerTasks is how many tasks the seed vendor org has waiting for its
// answer, so its To answer list shows several projects and languages.
const vendorAnswerTasks = 5

// seedVendorAnswers tops the seed vendor org's tasks waiting for its answer up
// to vendorAnswerTasks: the client's owner sends it the current task of jobs
// in progress, one file at a time so several files show, unassigned ones
// first. Only tasks nobody holds or the owner holds go: a task one of the
// client's people works (the in-house linguist's demo task) stays theirs.
// The answer trigger marks each waiting.
// Reseeding adds none while enough are waiting.
func seedVendorAnswers(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, clientID, vendorID int64) {
	if vendorID == 0 {
		return
	}
	var waiting int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_step_assignments WHERE vendor_tenant_id = $1 AND vendor_answer = 'waiting'`, vendorID).Scan(&waiting); err != nil {
		log.Printf("⚠ Failed to count the vendor's tasks to answer: %v", err)
		return
	}
	if waiting >= vendorAnswerTasks {
		return
	}
	owner, err := q.GetUserByEmail(ctx, seedid.OwnerEmail)
	if err != nil {
		log.Printf("⚠ Failed to find the seed owner: %v", err)
		return
	}
	tag, err := pool.Exec(ctx, `
		UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = NULL, vendor_sent_by = $2
		WHERE id IN (
			SELECT id FROM (
				SELECT jsa.id, jsa.assigned_to,
				       row_number() OVER (PARTITION BY f.id ORDER BY jsa.assigned_to IS NOT NULL, jsa.id) AS nth
				FROM job_step_assignments jsa
				JOIN jobs j ON j.current_step_id = jsa.id
				JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
				JOIN files f ON f.id = j.file_id
				JOIN projects p ON p.id = f.project_id
				WHERE p.tenant_id = $3 AND p.deleted_at IS NULL AND p.status = 'in_progress'
				  AND jsa.status = 'in_progress' AND ws.step_type IN ('human', 'hybrid')
				  AND jsa.vendor_tenant_id IS NULL AND jsa.vendor_answer IS NULL
				  AND (jsa.assigned_to IS NULL OR jsa.assigned_to = $2)
			) c
			ORDER BY nth, assigned_to IS NOT NULL, id
			LIMIT $4)`, vendorID, owner.ID, clientID, vendorAnswerTasks-waiting)
	if err != nil {
		log.Printf("⚠ Failed to send tasks to the vendor: %v", err)
		return
	}
	log.Printf("✓ Vendor work: %d more tasks wait for an answer from %s", tag.RowsAffected(), seedid.VendorOrgName)
}
