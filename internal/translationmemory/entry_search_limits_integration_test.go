package translationmemory_test

import (
	"context"
	"errors"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

// The entry search's time limits, on one TM with one entry. Each case builds
// its own Service, so the limits one case sets never reach another.
func TestIntegrationListEntries_Limits(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "LimitCorp")
	tm := testutil.SeedTM(t, q, tenant.ID, "Limit TM")
	if _, err := q.InsertTM(context.Background(), db.InsertTMParams{
		TmID: tm.ID, SourceLanguage: "en", TargetLanguage: "fr",
		SourceText: "Hello", TargetText: "Bonjour", CreatedBy: "test",
	}); err != nil {
		t.Fatalf("seed entry: %v", err)
	}
	tmID := tm.ID
	service := func() *translationmemory.Service { return translationmemory.NewService(q, pool) }

	t.Run("SearchOverTimeLimitIsAValidationError", func(t *testing.T) {
		s := service()
		translationmemory.SetSearchTimeouts(s, time.Nanosecond, time.Nanosecond)

		_, err := s.ListEntries(context.Background(), tmID, translationmemory.EntryFilter{Query: "hel+o", Regex: true})
		var verr translationmemory.ValidationError
		if !errors.As(err, &verr) {
			t.Fatalf("a search past the time limit must be a ValidationError (400), got %v", err)
		}
		if verr.Msg != "This search took too long. Choose a language first to search fewer entries." {
			t.Errorf("unexpected message %q", verr.Msg)
		}
	})

	t.Run("CountOverTimeLimitStillReturnsThePage", func(t *testing.T) {
		s := service()
		translationmemory.SetSearchTimeouts(s, time.Nanosecond, 5*time.Second)

		page, err := s.ListEntries(context.Background(), tmID, translationmemory.EntryFilter{Query: "hello"})
		if err != nil {
			t.Fatalf("a count past its limit must not fail the search, got %v", err)
		}
		if len(page.Matches) != 1 || page.Total != translationmemory.UnknownTotal {
			t.Errorf("got %d matches, total %d; want the match and an unknown total", len(page.Matches), page.Total)
		}
	})

	t.Run("LaterPagesSkipTheCount", func(t *testing.T) {
		s := service()
		page, err := s.ListEntries(context.Background(), tmID, translationmemory.EntryFilter{Query: "hello", Cursor: 1})
		if err != nil || page.Total != translationmemory.UnknownTotal {
			t.Fatalf("got total %d, err %v; want an unknown total, nil", page.Total, err)
		}
	})

	t.Run("CallerCancelIsNotAValidationError", func(t *testing.T) {
		s := service()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := s.ListEntries(ctx, tmID, translationmemory.EntryFilter{Query: "hello"})
		var verr translationmemory.ValidationError
		if err == nil || errors.As(err, &verr) {
			t.Fatalf("a request the caller cancelled is not the user's mistake, got %v", err)
		}
	})

	// The caller's own deadline running out is not the search's time limit: the
	// user did nothing wrong, so it must not come back as a 400.
	t.Run("CallerDeadlineIsNotAValidationError", func(t *testing.T) {
		s := service()
		ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
		defer cancel()
		time.Sleep(time.Millisecond)

		_, err := s.ListEntries(ctx, tmID, translationmemory.EntryFilter{Query: "hello"})
		var verr translationmemory.ValidationError
		if err == nil || errors.As(err, &verr) {
			t.Fatalf("an expired caller deadline is not the user's mistake, got %v", err)
		}
	})

	t.Run("SearchWithinTimeLimitSucceeds", func(t *testing.T) {
		s := service()
		page, err := s.ListEntries(context.Background(), tmID, translationmemory.EntryFilter{Query: "hel+o", Regex: true})
		if err != nil || page.Total != 1 {
			t.Fatalf("got total %d, err %v; want 1, nil", page.Total, err)
		}
	})
}
