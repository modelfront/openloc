package database_test

import (
	"context"
	"os"
	"testing"

	"github.com/pressly/goose/v3"
)

// The migration that splits the trial AI credit into two budgets keeps what
// was spent on the assistant's, gives translation a whole budget, keeps
// translation on where the credit ran it, and turns it off where the credit
// was off. Down joins the two again.
func TestIntegrationMigrateTrialCreditBudgets(t *testing.T) {
	const version = 20261221124110
	db := setupDB(t)
	ctx := context.Background()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS(migrationsDir()), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	if _, err := provider.UpTo(ctx, version-1); err != nil {
		t.Fatalf("up to the one before: %v", err)
	}
	org := func(slug string, on, translation bool, spent int64) int64 {
		t.Helper()
		var id int64
		if err := db.QueryRowContext(ctx, `INSERT INTO tenants (name, slug) VALUES ($1, $1) RETURNING id`, slug).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO shared_org_access (tenant_id, plan, state, ai_credit_cents, ai_credit_on, ai_credit_translation, ai_credit_spent_micros)
			VALUES ($1, 'trial', 'trial', 1000, $2, $3, $4)`, id, on, translation, spent); err != nil {
			t.Fatal(err)
		}
		return id
	}
	both := org("both", true, true, 6_000_000)
	assistant := org("assistant", true, false, 2_000_000)
	off := org("off", false, true, 9_000_000)
	if _, err := provider.UpTo(ctx, version); err != nil {
		t.Fatalf("up: %v", err)
	}
	type row struct {
		on, translation         bool
		spent, translationSpent int64
	}
	read := func(id int64) row {
		t.Helper()
		var r row
		if err := db.QueryRowContext(ctx, `SELECT ai_credit_on, ai_credit_translation_on, ai_credit_spent_micros, ai_credit_translation_spent_micros
			FROM shared_org_access WHERE tenant_id = $1`, id).Scan(&r.on, &r.translation, &r.spent, &r.translationSpent); err != nil {
			t.Fatal(err)
		}
		return r
	}
	for _, c := range []struct {
		name string
		id   int64
		want row
	}{
		{"both", both, row{true, true, 6_000_000, 0}},
		{"assistant alone", assistant, row{true, false, 2_000_000, 0}},
		{"turned off", off, row{false, false, 9_000_000, 0}},
	} {
		if got := read(c.id); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// No row has a translation limit of its own yet: the assistant's applies.
	var limits int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM shared_org_access WHERE ai_credit_translation_cents IS NOT NULL`).Scan(&limits); err != nil || limits != 0 {
		t.Errorf("%d rows with a translation limit (%v)", limits, err)
	}
	// The one-budget flag says translation only where both budgets are on: a
	// pod of the code before this one reads it while ai_credit_on is true.
	var stale int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM shared_org_access WHERE ai_credit_translation <> (ai_credit_on AND ai_credit_translation_on)`).Scan(&stale); err != nil || stale != 0 {
		t.Errorf("one-budget flag out of step on %d rows (%v)", stale, err)
	}

	// Down: translation's spend joins the assistant's. The one credit's
	// translation flag holds only where both budgets were on; a translation
	// budget alone turns nothing on.
	if _, err := db.ExecContext(ctx, `UPDATE shared_org_access SET ai_credit_translation_spent_micros = 1_000_000 WHERE tenant_id = $1`, both); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE shared_org_access SET ai_credit_on = false, ai_credit_translation_on = true WHERE tenant_id = $1`, off); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, version-1); err != nil {
		t.Fatalf("down: %v", err)
	}
	for _, c := range []struct {
		name            string
		id              int64
		on, translation bool
		spent           int64
	}{
		{"both", both, true, true, 7_000_000},
		{"assistant alone", assistant, true, false, 2_000_000},
		{"translation alone", off, false, false, 9_000_000},
	} {
		var on, translation bool
		var spent int64
		if err := db.QueryRowContext(ctx, `SELECT ai_credit_on, ai_credit_translation, ai_credit_spent_micros FROM shared_org_access WHERE tenant_id = $1`, c.id).Scan(&on, &translation, &spent); err != nil {
			t.Fatal(err)
		}
		if on != c.on || translation != c.translation || spent != c.spent {
			t.Errorf("down, %s: on %v, translation %v, spent %d; want %v, %v, %d", c.name, on, translation, spent, c.on, c.translation, c.spent)
		}
	}
}
