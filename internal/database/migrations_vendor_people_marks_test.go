package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeVendorPeopleMarks = int64(20261109072027)
	verVendorPeopleMarks       = int64(20261109153422)
)

// TestMigrationVendorPeopleMarks verifies the Down of migration
// 20261109153422: without analyses.vendor_tenant_id a vendor's analysis would
// read as its client's own, so Down deletes it and keeps the client's.
func TestMigrationVendorPeopleMarks(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verVendorPeopleMarks); err != nil {
		t.Fatalf("up to the vendor marks migration: %v", err)
	}
	client := f.scanID("insert client", `INSERT INTO tenants (name, slug) VALUES ('Client','client') RETURNING id`)
	vendor := f.scanID("insert vendor",
		`INSERT INTO tenants (name, slug, kind, client_tenant_id) VALUES ('Vendor','vendor','vendor',$1) RETURNING id`, client)
	profile := f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, client)
	project := f.scanID("insert project",
		`INSERT INTO projects (name, source_language, target_languages, tenant_id, settings_profile_id) VALUES ('P','en','{de}',$1,$2) RETURNING id`, client, profile)
	const insertAnalysis = `INSERT INTO analyses (tenant_id, project_id, name, source_language, vendor_tenant_id) VALUES ($1, $2, $3, 'en', $4) RETURNING id`
	clientRun := f.scanID("insert client analysis", insertAnalysis, client, project, "client run", nil)
	vendorRun := f.scanID("insert vendor analysis", insertAnalysis, client, project, "vendor run", vendor)

	if err := goose.DownTo(sqldb, dir, verBeforeVendorPeopleMarks); err != nil {
		t.Fatalf("down to pre-migration: %v", err)
	}
	f.count(1, `SELECT count(*) FROM analyses WHERE id = $1 AND deleted_at IS NOT NULL`, vendorRun)
	f.count(1, `SELECT count(*) FROM analyses WHERE id = $1 AND deleted_at IS NULL`, clientRun)
}
