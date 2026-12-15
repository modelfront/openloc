package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/qa"
	"openloc/internal/sliceutil"
	"openloc/internal/wordcount"
)

// The file context demo: an en→de project with an XLIFF 1.2 and an XLIFF 2.0 file whose units
// carry a key, developer notes and a character limit, so the editor's Context
// section has every row to show. The files are read by the XLIFF parser, so the
// segments hold what an upload of them stores.
//
// Its QA profile runs the length limit check as an error, and three units come
// with a draft: one longer than its limit, so the editor shows the counter over
// the limit and the finding that blocks the confirm, and two that fit.
//
// It lives in the second org, like the History and Plain-text demos.
const (
	fileContextDemoProjectName = "File context demo — XLIFF"
	fileContextDemoFileName    = "checkout-strings.xlf"
	fileContextDemoFileName2   = "account-strings.xlf"
	fileContextDemoQAProfile   = "File context demo: length limit"
)

// fileContextDemoDrafts is the German draft of a unit, by its key.
var fileContextDemoDrafts = map[string]string{
	"checkout.pay_button": "Jetzt bezahlen",
	"checkout.title":      "Buchung prüfen",
	"account.save":        "Speichern",
}

// fileContextDemoXLIFF covers each case: a limit with a note, a limit alone,
// a note alone, a limit in pixels (which the editor does not show), a unit
// with nothing but its text, and a group note its units inherit after the
// file header's note.
const fileContextDemoXLIFF = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="checkout.json" source-language="en" target-language="de" datatype="plaintext">
    <header>
      <note>Checkout flow of the booking site.</note>
    </header>
    <body>
      <trans-unit id="1" resname="checkout.pay_button" maxwidth="12" size-unit="char">
        <source>Pay now</source>
        <note>Button label on the payment page. The button does not grow.</note>
      </trans-unit>
      <trans-unit id="2" resname="checkout.title" maxwidth="30" size-unit="char">
        <source>Review your booking</source>
      </trans-unit>
      <trans-unit id="3" resname="checkout.terms">
        <source>By paying, you accept the terms of the property.</source>
        <note>"Property" is the hotel or apartment, not land.</note>
        <note>Legal reviewed this text: keep its meaning.</note>
      </trans-unit>
      <group id="confirmation">
        <note>Shown on the confirmation page after payment.</note>
        <trans-unit id="4" resname="checkout.badge" maxwidth="80" size-unit="pixel">
          <source>Best price</source>
        </trans-unit>
        <trans-unit id="5">
          <source>Thank you for your booking!</source>
        </trans-unit>
      </group>
    </body>
  </file>
</xliff>
`

// fileContextDemoXLIFF2 is the same kind of file in XLIFF 2.0: a unit name as
// the key, notes on the file and the unit, and a character limit.
const fileContextDemoXLIFF2 = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="2.0" xmlns="urn:oasis:names:tc:xliff:document:2.0"
       xmlns:slr="urn:oasis:names:tc:xliff:sizerestriction:2.0" srcLang="en" trgLang="de">
  <file id="account">
    <notes>
      <note>Account settings page.</note>
    </notes>
    <unit id="u1" name="account.save" slr:sizeRestriction="10">
      <notes>
        <note>Button label; keep it short.</note>
      </notes>
      <segment>
        <source>Save changes</source>
      </segment>
    </unit>
    <unit id="u2" name="account.email">
      <segment>
        <source>Email address</source>
      </segment>
    </unit>
  </file>
</xliff>
`

// healFileContextDemo creates the demo in the "acme" org unless a project by
// its name is already there.
func healFileContextDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, userID int64) {
	healSecondOrgDemo(ctx, q, pool, "File context demo", fileContextDemoProjectName,
		func(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID int64) (int64, error) {
			return createFileContextDemo(ctx, q, tx, tenantID, userID)
		})
}

func createFileContextDemo(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID, userID int64) (int64, error) {
	source, target := "en", "de"
	demo, err := createDemoProject(ctx, q, tenantID, userID, fileContextDemoProjectName, source, []string{target})
	if err != nil {
		return 0, err
	}
	qaProfile, err := q.CreateQAProfile(ctx, db.CreateQAProfileParams{
		TenantID: tenantID, Name: fileContextDemoQAProfile, Description: "A translation longer than its limit cannot be confirmed",
	})
	if err != nil {
		return 0, fmt.Errorf("create QA profile: %w", err)
	}
	if _, err := q.UpsertQARule(ctx, db.UpsertQARuleParams{
		ProfileID: qaProfile.ID, CheckType: qa.LengthLimitCheckType, Enabled: true, Severity: "error", Config: []byte(`{}`),
	}); err != nil {
		return 0, fmt.Errorf("create QA rule: %w", err)
	}
	if _, err := tx.Exec(ctx, `UPDATE settings_profiles SET qa_profile_id = $2 WHERE id = $1 AND tenant_id = $3`,
		demo.profileID, qaProfile.ID, tenantID); err != nil {
		return 0, fmt.Errorf("assign QA profile: %w", err)
	}
	files := []struct{ name, content string }{
		{fileContextDemoFileName, fileContextDemoXLIFF},
		{fileContextDemoFileName2, fileContextDemoXLIFF2},
	}
	for i, f := range files {
		if err := createFileContextDemoFile(ctx, q, tx, demo.projectID, i, f.name, f.content, target, demo.steps, userID); err != nil {
			return 0, fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return demo.projectID, nil
}

// createFileContextDemoFile parses one demo XLIFF and stores its file,
// segments, translations and started job.
func createFileContextDemoFile(ctx context.Context, q *db.Queries, tx pgx.Tx, projectID int64, index int, name, content, target string, steps []db.WorkflowStep, userID int64) error {
	segments, err := parser.XLIFF{}.Parse([]byte(content))
	if err != nil {
		return fmt.Errorf("parse demo XLIFF: %w", err)
	}
	fileID, err := createDemoFile(ctx, q, projectID, name, db.FileFormatXliff,
		fmt.Sprintf("seed/file-context-demo-%d-%d.xlf", projectID, index), len(segments))
	if err != nil {
		return err
	}

	words := 0
	for pos, seg := range segments {
		parser.ClipFileContext(&seg)
		wc := wordcount.CountWords(seg.Text, wordcount.Options{})
		words += wc
		notes, fileNotes := sliceutil.NonNil(seg.Notes), sliceutil.NonNil(seg.FileNotes)
		var maxLength *int32
		if seg.MaxLength > 0 {
			n := int32(seg.MaxLength)
			maxLength = &n
		}
		var segID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO segments (file_id, source_text, segment_key, position, word_count, context, string_id, notes, file_notes, max_length)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`,
			fileID, seg.Text, seg.Key, pos, wc, seg.Context, seg.StringID, notes, fileNotes, maxLength,
		).Scan(&segID); err != nil {
			return fmt.Errorf("insert segment %q: %w", seg.Key, err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO translations (segment_id, target_language, status, active_text) VALUES ($1, $2, 'needs_review', NULLIF($3, ''))`,
			segID, target, fileContextDemoDrafts[seg.StringID],
		); err != nil {
			return fmt.Errorf("insert translation %q: %w", seg.Key, err)
		}
	}
	job, err := q.CreateJob(ctx, db.CreateJobParams{FileID: fileID, TargetLanguage: target, WordCount: int32(words)})
	if err != nil {
		return fmt.Errorf("create job: %w", err)
	}
	if _, err := startDemoJob(ctx, q, job.ID, steps, userID); err != nil {
		return err
	}
	return nil
}
