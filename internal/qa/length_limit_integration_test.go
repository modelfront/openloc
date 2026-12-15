package qa_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/qa"
	"openloc/internal/segmentbulk"
	"openloc/internal/segmentprompt"
	"openloc/internal/testutil"
)

// lengthFixture is a French job of one file with a QA profile. Its rows are
// unconfirmed, with a target and, when limit is above 0, a segment limit.
type lengthFixture struct {
	regexFixture
	jobID int64
	pos   int32
}

func newLengthFixture(t *testing.T, prefix string) *lengthFixture {
	t.Helper()
	rf, cleanup := newRegexFixture(t, prefix, "fr")
	t.Cleanup(cleanup)
	return &lengthFixture{regexFixture: rf, jobID: testutil.SeedJob(t, rf.q, rf.fileID, "fr").ID}
}

func (f *lengthFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (f *lengthFixture) row(t *testing.T, target string, limit int) int64 {
	t.Helper()
	f.pos++
	seg := testutil.SeedSegment(t, f.q, f.fileID, fmt.Sprintf("Source %d", f.pos), f.pos)
	if limit > 0 {
		f.exec(t, `UPDATE segments SET max_length = $2 WHERE id = $1`, seg.ID, limit)
	}
	id := testutil.SeedTranslation(t, f.q, seg.ID, "fr", db.TranslationStatusNeedsReview).ID
	f.exec(t, `UPDATE translations SET active_text = $2 WHERE id = $1`, id, target)
	return id
}

func (f *lengthFixture) rule(t *testing.T, severity string, fixedLimit int) {
	t.Helper()
	body := map[string]any{"check_type": qa.LengthLimitCheckType, "enabled": true, "severity": severity}
	if fixedLimit > 0 {
		body["config"] = map[string]any{"max_length": fixedLimit}
	}
	if _, code, msg := f.postRule(t, body); code != http.StatusOK {
		t.Fatalf("create the length limit rule: %d %s", code, msg)
	}
}

// stored is the messages of the length findings saved for a translation.
func (f *lengthFixture) stored(t *testing.T, id int64) []string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT message FROM qa_results WHERE translation_id = $1 AND check_type = $2`, id, qa.LengthLimitCheckType)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

func (f *lengthFixture) wantStored(t *testing.T, path string, want map[int64][]string) {
	t.Helper()
	for id, msgs := range want {
		if got := f.stored(t, id); !slices.Equal(got, msgs) {
			t.Errorf("%s, row %d: length findings %q, want %q", path, id, got, msgs)
		}
	}
}

func (f *lengthFixture) runJob(t *testing.T, body any) {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/run-qa", f.jobID), body, f.user, f.tenant)
	testutil.AssertStatus(t, rec, http.StatusOK)
}

func (f *lengthFixture) confirmOne(t *testing.T, id int64, text string) int {
	t.Helper()
	return testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/files/%d/translations/%d", f.fileID, id),
		map[string]any{"human_text": text, "editing_time_ms": 0}, f.user, f.tenant).Code
}

func (f *lengthFixture) confirmMany(t *testing.T, ids ...int64) segmentbulk.Result {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/translations/confirm", f.jobID),
		map[string]any{"translation_ids": ids}, f.user, f.tenant)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data segmentbulk.Result `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	return body.Data
}

func (f *lengthFixture) status(t *testing.T, id int64) db.TranslationStatus {
	t.Helper()
	var s db.TranslationStatus
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM translations WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

const overSeven = "Target has 7 characters; the limit is 5"

// The segment's limit reaches the check on every path that runs QA: one
// segment, the whole job, a selection, and the confirms. A target as long as
// the limit fits, and a segment without a limit is never flagged.
func TestIntegration_LengthLimit_EveryRunPath(t *testing.T) {
	f := newLengthFixture(t, "qalen")
	f.rule(t, "error", 0)
	over := f.row(t, "Bonjour", 5)
	fits := f.row(t, "Bonjour", 7)
	noLimit := f.row(t, "Une phrase bien plus longue que les autres", 0)
	want := map[int64][]string{over: {overSeven}, fits: {}, noLimit: {}}
	clear := func() { f.exec(t, `DELETE FROM qa_results WHERE check_type = $1`, qa.LengthLimitCheckType) }

	got := f.runSegment(t, over)
	if len(got) != 1 || got[0].CheckType != qa.LengthLimitCheckType || got[0].Severity != "error" || got[0].Message != overSeven {
		t.Fatalf("segment run on the long target = %+v, want one %s error saying %q", got, qa.LengthLimitCheckType, overSeven)
	}
	for _, id := range []int64{fits, noLimit} {
		if got := f.runSegment(t, id); len(got) != 0 {
			t.Errorf("segment run on row %d = %+v, want no finding", id, got)
		}
	}
	f.wantStored(t, "segment run", want)

	clear()
	f.runJob(t, nil)
	f.wantStored(t, "job run", want)

	clear()
	f.runJob(t, map[string]any{"translation_ids": []int64{over, fits, noLimit}})
	f.wantStored(t, "selection run", want)

	clear()
	if code := f.confirmOne(t, over, "Bonjour"); code != http.StatusUnprocessableEntity {
		t.Errorf("confirm of the long target: %d, want 422", code)
	}
	if code := f.confirmOne(t, fits, "Bonjour"); code != http.StatusOK {
		t.Errorf("confirm of the target that fits: %d, want 200", code)
	}

	overToo := f.row(t, "Bonsoir", 5)
	fitsToo := f.row(t, "Salut", 5)
	res := f.confirmMany(t, overToo, fitsToo, noLimit)
	if len(res.Skipped) != 1 || res.Skipped[0].ID != overToo || res.Skipped[0].Reason != segmentbulk.QAError {
		t.Errorf("bulk confirm skipped %+v, want only the long target as qa_error", res.Skipped)
	}
	slices.Sort(res.Applied)
	if !slices.Equal(res.Applied, []int64{noLimit, fitsToo}) {
		t.Errorf("bulk confirm applied %v, want [%d %d]", res.Applied, noLimit, fitsToo)
	}
	for id, wantStatus := range map[int64]db.TranslationStatus{
		over: db.TranslationStatusNeedsReview, overToo: db.TranslationStatusNeedsReview,
		fits: db.TranslationStatusApproved, fitsToo: db.TranslationStatusApproved,
	} {
		if got := f.status(t, id); got != wantStatus {
			t.Errorf("row %d: status %s, want %s", id, got, wantStatus)
		}
	}
}

// At warning severity the finding is recorded and no confirm is blocked.
func TestIntegration_LengthLimit_WarningDoesNotBlock(t *testing.T) {
	f := newLengthFixture(t, "qalenw")
	f.rule(t, "warning", 0)
	one := f.row(t, "Bonjour", 5)
	many := f.row(t, "Bonsoir", 5)

	if got := f.runSegment(t, one); len(got) != 1 || got[0].Severity != "warning" || got[0].Message != overSeven {
		t.Fatalf("segment run = %+v, want one warning saying %q", got, overSeven)
	}
	if code := f.confirmOne(t, one, "Bonjour"); code != http.StatusOK {
		t.Errorf("confirm: %d, want 200", code)
	}
	if res := f.confirmMany(t, many); !slices.Equal(res.Applied, []int64{many}) || len(res.Skipped) != 0 {
		t.Errorf("bulk confirm = %+v, want the row applied", res)
	}
	for _, id := range []int64{one, many} {
		if got := f.status(t, id); got != db.TranslationStatusApproved {
			t.Errorf("row %d: status %s, want approved", id, got)
		}
	}
}

// The rule's fixed limit applies to a segment without a limit of its own. A
// segment's own limit wins, whether it is above or below the fixed one. The
// count leaves format tags out, so a target whose text fits is not flagged
// for its tags, and one whose text is too long is.
func TestIntegration_LengthLimit_FixedLimit(t *testing.T) {
	f := newLengthFixture(t, "qalenf")
	f.rule(t, "error", 6)
	onlyFixed := f.row(t, "Bonjour", 0)
	fileAbove := f.row(t, "Bonjour", 10)
	fileBelow := f.row(t, "Salut", 3)
	short := f.row(t, "Salut", 0)
	tagsFit := f.row(t, "Bonjour", 7)
	tagsOver := f.row(t, "Bonjour", 6)
	f.exec(t, `UPDATE translations SET active_rich_text = '<g id="1" ctype="bold">Bonjour</g>' WHERE id = ANY($1)`, []int64{tagsFit, tagsOver})
	want := map[int64][]string{
		onlyFixed: {"Target has 7 characters; the limit is 6"},
		fileAbove: {},
		fileBelow: {"Target has 5 characters; the limit is 3"},
		short:     {},
		tagsFit:   {},
		tagsOver:  {"Target has 7 characters; the limit is 6"},
	}

	for id := range want {
		f.runSegment(t, id)
	}
	f.wantStored(t, "segment run", want)

	f.exec(t, `DELETE FROM qa_results WHERE check_type = $1`, qa.LengthLimitCheckType)
	f.runJob(t, nil)
	f.wantStored(t, "job run", want)

	res := f.confirmMany(t, onlyFixed, fileAbove, fileBelow, short)
	skipped := []int64{}
	for _, s := range res.Skipped {
		skipped = append(skipped, s.ID)
	}
	slices.Sort(skipped)
	if !slices.Equal(skipped, []int64{onlyFixed, fileBelow}) {
		t.Errorf("bulk confirm skipped %v, want [%d %d]", skipped, onlyFixed, fileBelow)
	}
}

// The fixed limit is a whole number from 0 up; anything else is refused.
func TestIntegration_LengthLimit_ConfigValidation(t *testing.T) {
	f := newLengthFixture(t, "qalenc")
	for name, config := range map[string]any{
		"negative":      map[string]any{"max_length": -1},
		"text":          map[string]any{"max_length": "30"},
		"fraction":      map[string]any{"max_length": 12.5},
		"too large":     map[string]any{"max_length": 2147483648},
		"unknown field": map[string]any{"max_length": 30, "unit": "pixels"},
	} {
		_, code, msg := f.postRule(t, map[string]any{"check_type": qa.LengthLimitCheckType, "severity": "error", "config": config})
		if code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", name, code, msg)
		}
	}
	rule, code, msg := f.postRule(t, map[string]any{"check_type": qa.LengthLimitCheckType, "severity": "error", "config": map[string]any{"max_length": 30}})
	if code != http.StatusOK {
		t.Fatalf("a valid fixed limit: %d %s", code, msg)
	}
	var saved qa.LengthLimitConfig
	if err := json.Unmarshal(rule.Config, &saved); err != nil || saved.MaxLength != 30 {
		t.Errorf("saved config %s (%v), want max_length 30", rule.Config, err)
	}
}

// Another tenant can run the check on none of the job's rows, and nothing is
// saved for them.
func TestIntegration_LengthLimit_TenantIsolation(t *testing.T) {
	f := newLengthFixture(t, "qalena")
	f.rule(t, "error", 0)
	over := f.row(t, "Bonjour", 5)
	userB, tenantB := testutil.RegisterUser(t, f.q, "qalenb")

	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", fmt.Sprintf("/api/translations/%d/qa", over), nil},
		{"POST", fmt.Sprintf("/api/jobs/%d/run-qa", f.jobID), nil},
		{"POST", fmt.Sprintf("/api/jobs/%d/run-qa", f.jobID), map[string]any{"translation_ids": []int64{over}}},
		{"POST", fmt.Sprintf("/api/jobs/%d/translations/confirm", f.jobID), map[string]any{"translation_ids": []int64{over}}},
		{"PUT", fmt.Sprintf("/api/files/%d/translations/%d", f.fileID, over), map[string]any{"human_text": "Bonjour", "editing_time_ms": 0}},
	} {
		rec := testutil.DoRequest(t, f.router, c.method, c.path, c.body, userB, tenantB)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s as another tenant: %d, want 404", c.method, c.path, rec.Code)
		}
	}
	if got := f.stored(t, over); len(got) != 0 {
		t.Errorf("findings saved by another tenant's calls: %q", got)
	}
	if got := f.status(t, over); got != db.TranslationStatusNeedsReview {
		t.Errorf("status after another tenant's confirms: %s", got)
	}
}

// The QA check an AI prompt runs reads the limit it is given with each
// segment, and saves nothing.
func TestIntegration_LengthLimit_PromptFindings(t *testing.T) {
	f := newLengthFixture(t, "qalenp")
	f.rule(t, "error", 0)
	over := f.row(t, "Bonjour", 5)
	fits := f.row(t, "Bonjour", 7)

	ctx := context.Background()
	check, err := qa.NewService(f.q).PromptFindings(ctx, f.jobID, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	found, err := check(ctx, []segmentprompt.QASegment{
		{TranslationID: over, Source: "Source 1", Target: "Bonjour", MaxLength: 5},
		{TranslationID: fits, Source: "Source 2", Target: "Bonjour", MaxLength: 7},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := found[over]; len(got) != 1 || got[0].Check != qa.LengthLimitCheckType || got[0].Message != overSeven {
		t.Errorf("findings for the long target = %+v, want one saying %q", got, overSeven)
	}
	if got := found[fits]; len(got) != 0 {
		t.Errorf("findings for the target that fits = %+v, want none", got)
	}
	f.wantStored(t, "prompt check", map[int64][]string{over: {}, fits: {}})
}
