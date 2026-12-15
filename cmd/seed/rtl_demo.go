package main

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/wordcount"
)

// The right-to-left demo: an English project into Arabic and Hebrew, for
// checking that the editor shows each translation right to left. Its units
// cover a translation that opens with a Latin name, paired tags, a
// placeholder and an empty row.
//
// It lives in the second org, like the History and File context demos.
const (
	rtlDemoProjectName = "Right-to-left demo — Arabic and Hebrew"
	rtlDemoFileName    = "account-strings.xlf"
)

const rtlDemoXLIFF = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="account.json" source-language="en" datatype="plaintext">
    <body>
      <trans-unit id="1"><source>Welcome to your account.</source></trans-unit>
      <trans-unit id="2"><source>Acme Cloud keeps your files safe.</source></trans-unit>
      <trans-unit id="3"><source>Click <bpt id="1">&lt;b&gt;</bpt>Save<ept id="1">&lt;/b&gt;</ept> to keep your changes.</source></trans-unit>
      <trans-unit id="4"><source>You have <ph id="2">{count}</ph> new messages.</source></trans-unit>
      <trans-unit id="5"><source>Sign out</source></trans-unit>
    </body>
  </file>
</xliff>
`

type rtlDemoTarget struct{ text, richText string }

// rtlDemoTranslations holds each language's translation per unit, in file
// order; an empty text leaves the row untranslated.
var rtlDemoTranslations = map[string][]rtlDemoTarget{
	"ar": {
		{text: "مرحبا بك في حسابك."},
		{text: "Acme Cloud يحفظ ملفاتك بأمان."},
		{text: "انقر على حفظ للاحتفاظ بتغييراتك.", richText: `انقر على <bpt id="1">&lt;b&gt;</bpt>حفظ<ept id="1">&lt;/b&gt;</ept> للاحتفاظ بتغييراتك.`},
		{text: "لديك {count} رسائل جديدة.", richText: `لديك <ph id="2">{count}</ph> رسائل جديدة.`},
		{},
	},
	"he": {
		{text: "ברוכים הבאים לחשבון שלך."},
		{text: "Acme Cloud שומר על הקבצים שלך."},
		{text: "לחצו על שמירה כדי לשמור את השינויים.", richText: `לחצו על <bpt id="1">&lt;b&gt;</bpt>שמירה<ept id="1">&lt;/b&gt;</ept> כדי לשמור את השינויים.`},
		{text: "יש לך {count} הודעות חדשות.", richText: `יש לך <ph id="2">{count}</ph> הודעות חדשות.`},
		{},
	},
}

var rtlDemoTargets = []string{"ar", "he"}

func healRTLDemo(ctx context.Context, q *db.Queries, pool *pgxpool.Pool, userID int64) {
	healSecondOrgDemo(ctx, q, pool, "Right-to-left demo", rtlDemoProjectName,
		func(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID int64) (int64, error) {
			return createRTLDemo(ctx, q, tx, tenantID, userID)
		})
}

func createRTLDemo(ctx context.Context, q *db.Queries, tx pgx.Tx, tenantID, userID int64) (int64, error) {
	source := "en"
	segments, err := parser.XLIFF{}.Parse([]byte(rtlDemoXLIFF))
	if err != nil {
		return 0, fmt.Errorf("parse demo XLIFF: %w", err)
	}
	for _, lang := range rtlDemoTargets {
		if len(rtlDemoTranslations[lang]) != len(segments) {
			return 0, fmt.Errorf("%s: %d translations for %d segments", lang, len(rtlDemoTranslations[lang]), len(segments))
		}
	}

	demo, err := createDemoProject(ctx, q, tenantID, userID, rtlDemoProjectName, source, rtlDemoTargets)
	if err != nil {
		return 0, err
	}
	fileID, err := createDemoFile(ctx, q, demo.projectID, rtlDemoFileName, db.FileFormatXliff,
		fmt.Sprintf("seed/rtl-demo-%d.xlf", demo.projectID), len(segments))
	if err != nil {
		return 0, err
	}

	words := 0
	for pos, seg := range segments {
		wc := wordcount.CountWords(seg.Text, wordcount.Options{})
		words += wc
		var richText *string
		if seg.RichText != "" {
			richText = &seg.RichText
		}
		var segID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO segments (file_id, source_text, source_rich_text, segment_key, position, word_count)
			 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			fileID, seg.Text, richText, seg.Key, pos, wc,
		).Scan(&segID); err != nil {
			return 0, fmt.Errorf("insert segment %q: %w", seg.Key, err)
		}
		for _, lang := range rtlDemoTargets {
			if err := insertRTLDemoTranslation(ctx, q, tx, segID, lang, rtlDemoTranslations[lang][pos]); err != nil {
				return 0, fmt.Errorf("insert %s translation %q: %w", lang, seg.Key, err)
			}
		}
	}
	for _, lang := range rtlDemoTargets {
		job, err := q.CreateJob(ctx, db.CreateJobParams{FileID: fileID, TargetLanguage: lang, WordCount: int32(words)})
		if err != nil {
			return 0, fmt.Errorf("create %s job: %w", lang, err)
		}
		if _, err := startDemoJob(ctx, q, job.ID, demo.steps, userID); err != nil {
			return 0, err
		}
	}
	return demo.projectID, nil
}

// insertRTLDemoTranslation writes a machine translation awaiting review, or an
// empty row when the demo has no text for it.
func insertRTLDemoTranslation(ctx context.Context, q *db.Queries, tx pgx.Tx, segID int64, lang string, t rtlDemoTarget) error {
	if t.text == "" {
		_, err := q.CreateTranslation(ctx, db.CreateTranslationParams{
			SegmentID: segID, TargetLanguage: lang, Status: db.TranslationStatusNeedsReview,
		})
		return err
	}
	var richText *string
	if t.richText != "" {
		richText = &t.richText
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO translations (segment_id, target_language, status, active_text, active_rich_text, origin)
		 VALUES ($1, $2, 'needs_review', $3, $4, 'mt')`,
		segID, lang, t.text, richText,
	)
	return err
}
