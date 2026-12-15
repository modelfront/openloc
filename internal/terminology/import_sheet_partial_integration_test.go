package terminology_test

import (
	"errors"
	"fmt"
	"iter"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/terminology"
	"openloc/internal/testutil"
)

// rowsThenError yields n good rows (source, target) and then a read error.
func rowsThenError(n int) iter.Seq2[[]string, error] {
	return func(yield func([]string, error) bool) {
		for i := range n {
			if !yield([]string{fmt.Sprintf("term %d", i), fmt.Sprintf("término %d", i)}, nil) {
				return
			}
		}
		yield(nil, errors.New("xml: unexpected EOF"))
	}
}

// A file that turns unreadable part way keeps the rows written before it. The
// import says so in the result, so the caller shows them and does not send the
// file again blind.
func TestIntegrationSheetImport_StopsAtAnUnreadableRow(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := testutil.Ctx()
	tenant := testutil.SeedTenant(t, q, "SheetPartial")
	user := testutil.SeedUser(t, q, tenant.ID, "sheet-partial@test.com", "pass")
	svc := terminology.NewService(q, pool)
	mapping := terminology.SheetMapping{Columns: []terminology.ColumnMapping{
		{Column: "A", Field: terminology.FieldSourceTerm},
		{Column: "B", Field: terminology.FieldTargetTerm, Language: "es"},
	}}
	countTerms := func(baseID int64) int {
		t.Helper()
		rows, err := q.ListConceptTermsForExport(ctx, baseID)
		if err != nil {
			t.Fatal(err)
		}
		return len(rows)
	}

	t.Run("after rows were written", func(t *testing.T) {
		base := testutil.SeedTermBase(t, q, tenant.ID, "Partial", "en", "")
		// 250 rows: one full batch and a part of the next.
		res, err := svc.ImportRowsForTest(ctx, base, user.ID, mapping, rowsThenError(250))
		if err != nil {
			t.Fatalf("err = %v, want the partial result without an error", err)
		}
		if res.Imported != 250 || res.Terms != 500 {
			t.Fatalf("result = %+v, want 250 concepts and 500 terms", res)
		}
		if want := "The file could not be read after row 250. The rows before it were imported."; res.Warning != want {
			t.Fatalf("warning = %q, want %q", res.Warning, want)
		}
		if got := countTerms(base.ID); got != 500 {
			t.Fatalf("stored %d terms, want 500", got)
		}
		stored, err := q.GetTermBase(ctx, db.GetTermBaseParams{ID: base.ID, TenantID: tenant.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(stored.TargetLanguages) != 1 || stored.TargetLanguages[0] != "es" {
			t.Fatalf("target languages = %v, want [es]", stored.TargetLanguages)
		}
	})

	t.Run("before any row was written", func(t *testing.T) {
		base := testutil.SeedTermBase(t, q, tenant.ID, "Nothing", "en", "")
		_, err := svc.ImportRowsForTest(ctx, base, user.ID, mapping, rowsThenError(0))
		var ierr terminology.ImportError
		if !errors.As(err, &ierr) || ierr.Msg != "The file could not be read." {
			t.Fatalf("err = %v, want the ImportError \"The file could not be read.\"", err)
		}
		if got := countTerms(base.ID); got != 0 {
			t.Fatalf("stored %d terms, want none", got)
		}
	})
}
