package vendorwork_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/metrics"
)

// An Import XLIFF that only unlocks an Approved segment approves nothing: its
// history row keeps the status it found so the History panel can say
// Unlocked, but neither the client's nor the vendor's Post-editing volume
// counts it. An import that approves the segment counts, in both.
func TestIntegrationVendorUnlockOnlyImportIsNotPostEditing(t *testing.T) {
	f := newActingFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE segments SET word_count = 3
		WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, f.translationID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE translations
		SET active_text = 'Hallo', status = 'approved', confirmed_via = 'user', locked = true WHERE id = $1`, f.translationID); err != nil {
		t.Fatal(err)
	}
	client := metrics.Scope{TenantID: f.client.ID}
	vendor := metrics.Scope{TenantID: f.client.ID, VendorID: f.vendor.ID}
	clientBefore, vendorBefore := processedWords(t, f, client), processedWords(t, f, vendor)

	// The file confirms the segment and drops the export's lock: an unlock.
	f.reimportXLIFF(t, "&force=true", func(xliff string) string {
		return strings.Replace(withTarget(t, xliff, `<target state="translated">Hallo</target>`), ` openloc:locked="yes"`, "", 1)
	})
	var status string
	var locked, lockOnly bool
	if err := f.pool.QueryRow(ctx, `SELECT t.status::text, t.locked, coalesce((h.details->>'lock_only')::boolean, false)
		FROM translations t JOIN translation_history h ON h.translation_id = t.id
		WHERE t.id = $1 AND h.kind = 'approved' AND h.created_by = $2 AND h.vendor_tenant_id = $3`,
		f.translationID, f.vLing.ID, f.vendor.ID).Scan(&status, &locked, &lockOnly); err != nil {
		t.Fatalf("the unlock wrote no approved history row for the vendor's member: %v", err)
	}
	if status != "approved" || locked || !lockOnly {
		t.Fatalf("after the unlock: status=%s locked=%v lock_only=%v, want approved, unlocked, lock_only", status, locked, lockOnly)
	}
	if got := processedWords(t, f, client); got != clientBefore {
		t.Errorf("client Post-editing volume: %d words after an unlock-only import, want %d", got, clientBefore)
	}
	if got := processedWords(t, f, vendor); got != vendorBefore {
		t.Errorf("vendor Post-editing volume: %d words after an unlock-only import, want %d", got, vendorBefore)
	}

	// Sent back to review, then approved again: the approval counts.
	f.reimportXLIFF(t, "&force=true", func(xliff string) string {
		return withTarget(t, xliff, `<target state="needs-review-translation">Hallo</target>`)
	})
	f.reimportTarget(t, `<target state="translated">Hallo</target>`)
	if got := processedWords(t, f, client); got != clientBefore+3 {
		t.Errorf("client Post-editing volume: %d words after an approving import, want %d", got, clientBefore+3)
	}
	if got := processedWords(t, f, vendor); got != vendorBefore+3 {
		t.Errorf("vendor Post-editing volume: %d words after an approving import, want %d", got, vendorBefore+3)
	}
}

// An Import XLIFF that only unlocks a segment quality prediction approved is
// no new machine approval: Auto-approved by person still shows the machine's
// approval alone, not a second one under the vendor.
func TestIntegrationVendorUnlockOnlyImportIsNotAutoApproval(t *testing.T) {
	f := newActingFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE segments SET word_count = 3
		WHERE id = (SELECT segment_id FROM translations WHERE id = $1)`, f.translationID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE translations SET active_text = 'Hallo', status = 'auto_approved',
		predict_outcome = 'approved', origin = 'mt', locked = true WHERE id = $1`, f.translationID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.q.InsertTranslationHistory(ctx, db.InsertTranslationHistoryParams{
		TranslationID: f.translationID, Kind: db.TranslationHistoryKindAutoApproved, Details: []byte("{}"),
	}); err != nil {
		t.Fatal(err)
	}
	client := metrics.Scope{TenantID: f.client.ID}
	before := fmt.Sprint(measured(t, f, client, "auto_approved", "user").Rows)
	if !strings.Contains(before, "words:3") {
		t.Fatalf("Auto-approved by person before the import: %s, want the machine's 3 words", before)
	}

	f.reimportXLIFF(t, "&force=true", func(xliff string) string {
		return strings.Replace(withTarget(t, xliff, `<target state="translated">Hallo</target>`), ` openloc:locked="yes"`, "", 1)
	})
	var lockOnly int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM translation_history
		WHERE translation_id = $1 AND kind = 'auto_approved' AND details->>'lock_only' = 'true' AND vendor_tenant_id = $2`,
		f.translationID, f.vendor.ID).Scan(&lockOnly); err != nil || lockOnly != 1 {
		t.Fatalf("the unlock wrote %d lock-only auto_approved rows for the vendor (%v), want 1", lockOnly, err)
	}
	if after := fmt.Sprint(measured(t, f, client, "auto_approved", "user").Rows); after != before {
		t.Errorf("Auto-approved by person after an unlock-only import: %s, want %s", after, before)
	}
}

// measured runs measure over the last day, as scope reads it.
func measured(t *testing.T, f actingFixture, scope metrics.Scope, measure string, dims ...string) *metrics.Result {
	t.Helper()
	now := time.Now()
	res, err := scope.Run(context.Background(), f.pool, metrics.Request{
		Measure: measure, Dimensions: dims, From: now.AddDate(0, 0, -1), To: now.AddDate(0, 0, 1),
	})
	if err != nil {
		t.Fatalf("%s: %v", measure, err)
	}
	return res
}

// processedWords is the words_processed total over the last day, as scope
// reads it.
func processedWords(t *testing.T, f actingFixture, scope metrics.Scope) int64 {
	t.Helper()
	res := measured(t, f, scope, "words_processed")
	var words int64
	for _, row := range res.Rows {
		switch v := row["words"].(type) {
		case int64:
			words += v
		case int32:
			words += int64(v)
		case float64:
			words += int64(v)
		case nil:
		default:
			t.Fatalf("words is %T", v)
		}
	}
	return words
}
