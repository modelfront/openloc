package database_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// Rules the database itself enforces, whatever the code above it checks. Each
// statement breaks exactly one rule, and the error must name that rule.
func TestIntegrationDatabaseRefusesInvalidRows(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()

	client := testutil.SeedTenant(t, q, "Client").ID
	user := testutil.SeedUser(t, q, client, "inviter@test.com", "password123").ID
	project := testutil.SeedProject(t, q, client, "P", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "f.xliff", db.FileFormatXliff)
	segment := testutil.SeedSegment(t, q, file.ID, "Text", 0)
	translation := testutil.SeedTranslation(t, q, segment.ID, "de", db.TranslationStatusNeedsReview).ID

	const insertInvite = `INSERT INTO invites (tenant_id, email, role, invited_by, token, expires_at, kind, vendor_org_name)
		VALUES ($1, 'new@test.com', 'admin', $2, 'tok', now() + interval '7 days', $3, $4)`
	const insertExtension = `INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, tier)
		VALUES ($1, 'x', 'x', '1.0.0', 1, '{qe}', '{}', 'k', 'x', 'official')`
	const insertProfile = `INSERT INTO segmentation_profiles (tenant_id, name, source_languages, definition)
		VALUES ($1, 'S', '{fr,""}', '{"mode":"sentence","rules":[],"abbreviations":[],"number_abbreviations":[]}')`

	for _, c := range []struct {
		name, constraint, query string
		args                    []any
	}{
		{"vendor organization without a client", "tenants_vendor_has_client",
			`INSERT INTO tenants (name, slug, kind) VALUES ('V', 'v', 'vendor')`, nil},
		{"customer organization with a client", "tenants_vendor_has_client",
			`INSERT INTO tenants (name, slug, client_tenant_id) VALUES ('C', 'c', $1)`, []any{client}},
		{"unknown organization kind", "tenants_kind_check",
			`INSERT INTO tenants (name, slug, kind) VALUES ('K', 'k', 'partner')`, nil},
		{"vendor-organization invite without a name", "invites_vendor_org_has_name",
			insertInvite, []any{client, user, "vendor_org", nil}},
		{"member invite with an organization name", "invites_vendor_org_has_name",
			insertInvite, []any{client, user, "member", "Named"}},
		{"unknown invite kind", "invites_kind_check",
			insertInvite, []any{client, user, "partner", nil}},
		{"empty target without tags", "translations_empty_target_has_tags",
			`UPDATE translations SET active_text = '', active_rich_text = NULL WHERE id = $1`, []any{translation}},
		{"unknown confirmation source", "translations_confirmed_via_check",
			`UPDATE translations SET confirmed_via = 'import' WHERE id = $1`, []any{translation}},
		{"unknown integration trust level", "extensions_tier_check", insertExtension, []any{client}},
		{"unknown trust level in a policy", "extension_policies_allowed_tiers_check",
			`INSERT INTO extension_policies (tenant_id, allowed_tiers) VALUES ($1, '{community}')`, []any{client}},
		{"empty language code in a segmentation profile", "segmentation_profiles_source_languages_check",
			insertProfile, []any{client}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := pool.Exec(ctx, c.query, c.args...)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.ConstraintName != c.constraint {
				t.Errorf("err = %v, want a violation of %s", err, c.constraint)
			}
		})
	}
}
