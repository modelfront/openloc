package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeDropLegacyDomain = int64(20261118175809)
	verDropLegacyDomain       = int64(20261119082221)
)

// TestMigrationDropLegacyDomain verifies migration 20261119082221: a domain
// still only in the free-text columns becomes a Domain label pick before the
// columns go (matched case-insensitively, a new value spelled as on the
// project), an existing pick is kept, other tenants are untouched, and Down
// fills the columns again from the picks.
func TestMigrationDropLegacyDomain(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeDropLegacyDomain); err != nil {
		t.Fatalf("up to before the drop: %v", err)
	}
	tenantA := f.scanID("insert tenant A", `INSERT INTO tenants (name, slug) VALUES ('A','a') RETURNING id`)
	tenantB := f.scanID("insert tenant B", `INSERT INTO tenants (name, slug) VALUES ('B','b') RETURNING id`)
	domainDef := func(tenant int64) int64 {
		return f.scanID("domain label", `SELECT id FROM label_definitions WHERE tenant_id = $1 AND system_key = 'domain'`, tenant)
	}
	defA, defB := domainDef(tenantA), domainDef(tenantB)
	finance := f.scanID("insert Finance", `INSERT INTO label_values (label_definition_id, value) VALUES ($1, 'Finance') RETURNING id`, defA)
	legal := f.scanID("insert Legal", `INSERT INTO label_values (label_definition_id, value) VALUES ($1, 'Legal') RETURNING id`, defA)

	profile := func(tenant int64) int64 {
		return f.scanID("insert profile", `INSERT INTO settings_profiles (tenant_id) VALUES ($1) RETURNING id`, tenant)
	}
	project := func(tenant int64, domain string) int64 {
		return f.scanID("insert project",
			`INSERT INTO projects (name, source_language, target_languages, tenant_id, settings_profile_id, domain, client)
			 VALUES ('P','en','{de}',$1,$2,$3,'Acme') RETURNING id`, tenant, profile(tenant), domain)
	}
	template := func(tenant int64, domain string) int64 {
		return f.scanID("insert template",
			`INSERT INTO templates (name, tenant_id, settings_profile_id, domain) VALUES ('T',$1,$2,$3) RETURNING id`,
			tenant, profile(tenant), domain)
	}
	matched := project(tenantA, "  finance ")      // an existing value, other case and spaces
	newValue := project(tenantA, "Patents")        // a value the label does not have yet
	newOnTemplate := template(tenantA, "patents ") // the same value, folded into one
	kept := project(tenantA, "Travel")             // already picked: the pick stays
	f.exec("pick Legal", `INSERT INTO project_labels (project_id, label_definition_id, label_value_id) VALUES ($1, $2, $3)`, kept, defA, legal)
	otherTenant := project(tenantB, "Finance")

	if err := goose.UpTo(sqldb, dir, verDropLegacyDomain); err != nil {
		t.Fatalf("up to the drop: %v", err)
	}
	pickOf := func(table, idCol string, id int64) string {
		var v string
		if err := sqldb.QueryRow(`SELECT lv.value FROM `+table+` x JOIN label_values lv ON lv.id = x.label_value_id
			JOIN label_definitions d ON d.id = x.label_definition_id AND d.system_key = 'domain' WHERE x.`+idCol+` = $1`, id).Scan(&v); err != nil {
			t.Fatalf("%s %d domain pick: %v", table, id, err)
		}
		return v
	}
	for _, c := range []struct {
		name, got, want string
	}{
		{"existing value", pickOf("project_labels", "project_id", matched), "Finance"},
		{"new value", pickOf("project_labels", "project_id", newValue), "Patents"},
		{"template", pickOf("template_labels", "template_id", newOnTemplate), "Patents"},
		{"kept pick", pickOf("project_labels", "project_id", kept), "Legal"},
	} {
		if c.got != c.want {
			t.Errorf("%s: pick %q, want %q", c.name, c.got, c.want)
		}
	}
	f.count(1, `SELECT count(*) FROM label_values WHERE label_definition_id = $1 AND lower(value) = 'patents'`, defA)
	f.count(1, `SELECT count(*) FROM label_values WHERE label_definition_id = $1 AND id = $2`, defA, finance)
	f.count(1, `SELECT count(*) FROM label_values WHERE label_definition_id = $1 AND value = 'Finance'`, defB)
	// The other tenant's project picks its own tenant's value, never tenant A's.
	f.count(1, `SELECT count(*) FROM project_labels pl JOIN label_values lv ON lv.id = pl.label_value_id
		WHERE pl.project_id = $1 AND pl.label_definition_id = $2 AND lv.label_definition_id = $2 AND lv.value = 'Finance'`, otherTenant, defB)
	f.count(0, `SELECT count(*) FROM label_values WHERE label_definition_id = $1 AND value = 'Travel'`, defA)
	f.count(0, `SELECT count(*) FROM information_schema.columns
		WHERE (table_name = 'projects' AND column_name IN ('domain', 'client')) OR (table_name = 'templates' AND column_name = 'domain')`)

	if err := goose.DownTo(sqldb, dir, verBeforeDropLegacyDomain); err != nil {
		t.Fatalf("down to before the drop: %v", err)
	}
	f.count(1, `SELECT count(*) FROM projects WHERE id = $1 AND domain = 'Patents' AND client IS NULL`, newValue)
	f.count(1, `SELECT count(*) FROM projects WHERE id = $1 AND domain = 'Legal'`, kept)
	f.count(1, `SELECT count(*) FROM templates WHERE id = $1 AND domain = 'Patents'`, newOnTemplate)
}
