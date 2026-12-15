package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verPasswordChangedAt         = int64(20261116110013)
	verClearFormerMemberDefaults = int64(20261116111434)
)

// TestMigrationClearFormerMemberWork verifies migration 20261116111434: a
// default assignee who left the step's org is cleared, and an open task still
// on someone who left the org that gave it (the job's org, or the vendor org
// for a task in a vendor's queue) goes back to the queue, its vendor kept.
// Members, done tasks and other orgs are untouched.
func TestMigrationClearFormerMemberWork(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}
	if err := goose.UpTo(sqldb, dir, verPasswordChangedAt); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}

	client := f.scanID("tenant", `INSERT INTO tenants (name, slug) VALUES ('Client','client') RETURNING id`)
	vendor := f.scanID("vendor", `INSERT INTO tenants (name, slug, kind, client_tenant_id) VALUES ('Vendor','vendor','vendor',$1) RETURNING id`, client)
	user := func(email string) int64 {
		return f.scanID("user", `INSERT INTO users (email, name) VALUES ($1,$1) RETURNING id`, email)
	}
	member := func(u, tenant int64) {
		f.scanID("membership", `INSERT INTO memberships (user_id, tenant_id, role) VALUES ($1,$2,'linguist') RETURNING id`, u, tenant)
	}
	stays, gone := user("stays@test.com"), user("gone@test.com")
	vStays, vGone := user("vstays@test.com"), user("vgone@test.com")
	member(stays, client)
	member(gone, vendor) // a member elsewhere, not of the client
	member(vStays, vendor)
	member(vGone, client) // a member of the client, not of the vendor

	profile := f.scanID("profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, client)
	project := f.scanID("project", `INSERT INTO projects (tenant_id, settings_profile_id, name, source_language, target_languages)
		VALUES ($1,$2,'P','en','{de}') RETURNING id`, client, profile)
	file := f.scanID("file", `INSERT INTO files (project_id, name, format, storage_path) VALUES ($1,'f.txt','txt','x') RETURNING id`, project)
	step := func(order int, def any) int64 {
		return f.scanID("step", `INSERT INTO workflow_steps (settings_profile_id, name, step_order, default_assignee)
			VALUES ($1,'S',$2,$3) RETURNING id`, profile, order, def)
	}
	goneDefault, staysDefault := step(0, gone), step(1, stays)
	langs := []string{"de", "fr", "es", "it", "nl", "pt", "pl"}
	task := func(who int64, status string, vendorID any) int64 {
		lang := langs[0]
		langs = langs[1:]
		job := f.scanID("job", `INSERT INTO jobs (file_id, target_language) VALUES ($1,$2) RETURNING id`, file, lang)
		return f.scanID("task", `INSERT INTO job_step_assignments (job_id, workflow_step_id, assigned_to, status, vendor_tenant_id)
			VALUES ($1,$2,$3,$4,$5) RETURNING id`, job, staysDefault, who, status, vendorID)
	}
	goneOpen, goneWaiting, goneDone := task(gone, "in_progress", nil), task(gone, "pending", nil), task(gone, "completed", nil)
	staysOpen := task(stays, "in_progress", nil)
	vGoneOpen, vGoneDone := task(vGone, "in_progress", vendor), task(vGone, "completed", vendor)
	vStaysOpen := task(vStays, "in_progress", vendor)

	if err := goose.UpTo(sqldb, dir, verClearFormerMemberDefaults); err != nil {
		t.Fatalf("up to the migration: %v", err)
	}

	f.count(0, `SELECT count(*) FROM workflow_steps WHERE id = $1 AND default_assignee IS NOT NULL`, goneDefault)
	f.count(1, `SELECT count(*) FROM workflow_steps WHERE id = $1 AND default_assignee = $2`, staysDefault, stays)
	on := func(id, who int64, want int) {
		t.Helper()
		f.count(want, `SELECT count(*) FROM job_step_assignments WHERE id = $1 AND assigned_to = $2`, id, who)
	}
	on(goneOpen, gone, 0)
	on(goneWaiting, gone, 0)
	on(goneDone, gone, 1)
	on(staysOpen, stays, 1)
	on(vGoneOpen, vGone, 0)
	on(vGoneDone, vGone, 1)
	on(vStaysOpen, vStays, 1)
	f.count(1, `SELECT count(*) FROM job_step_assignments WHERE id = $1 AND vendor_tenant_id = $2 AND assigned_to IS NULL`, vGoneOpen, vendor)

	if err := goose.DownTo(sqldb, dir, verPasswordChangedAt); err != nil {
		t.Fatalf("down: %v", err)
	}
}
