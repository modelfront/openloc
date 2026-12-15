package analysis

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/xuri/excelize/v2"
	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// Two German files and one French file. Each band gets distinct numbers so a
// column read from the wrong band shows up as a wrong value.
func exportFixture() []db.JobAnalysis {
	return []db.JobAnalysis{
		{JobNameSnapshot: "b.docx", TargetLanguage: "de-DE",
			NewSegments: 4, NewWords: 40, NewCharacters: 400, NewWordsAutoApproved: 10,
			Tm100Segments: 2, Tm100Words: 20, Tm100Characters: 200, Tm100SegmentsAutoApproved: 1},
		{JobNameSnapshot: "a.docx", TargetLanguage: "fr-FR",
			RepetitionsSegments: 1, RepetitionsWords: 3, RepetitionsCharacters: 15},
		{JobNameSnapshot: "a.docx", TargetLanguage: "de-DE",
			Tm101Segments: 5, Tm101Words: 50, Tm101Characters: 500, Tm101CharactersAutoApproved: 500,
			Tm6584Segments: 1, Tm6584Words: 7, Tm6584Characters: 30,
			Tm8599Segments: 3, Tm8599Words: 9, Tm8599Characters: 45, Tm8599WordsAutoApproved: 2},
	}
}

// mustTable is exportRows that fails the test on an error.
func mustTable(t *testing.T, rows []db.JobAnalysis) exportTable {
	t.Helper()
	table, err := exportRows(rows, nil)
	if err != nil {
		t.Fatal(err)
	}
	return table
}

// col returns the header index of name, failing when it is missing.
func col(t *testing.T, header []string, name string) int {
	t.Helper()
	for i, h := range header {
		if h == name {
			return i
		}
	}
	t.Fatalf("column %q missing from header %v", name, header)
	return -1
}

func TestExportHeader_EveryBandWithAllMetricsAndNoTotal(t *testing.T) {
	h := mustTable(t, exportFixture()).header()
	if len(h) != 2+6*6 {
		t.Fatalf("columns: want 38, got %d", len(h))
	}
	want := []string{"File", "Target language",
		"Repetitions segments", "Repetitions segments auto-approved",
		"Repetitions words", "Repetitions words auto-approved",
		"Repetitions characters", "Repetitions characters auto-approved",
		"New segments"}
	for i, w := range want {
		if h[i] != w {
			t.Errorf("column %d: want %q, got %q", i, w, h[i])
		}
	}
	if got := h[len(h)-1]; got != "101% characters auto-approved" {
		t.Errorf("last column: want %q, got %q", "101% characters auto-approved", got)
	}
	for _, c := range h {
		if strings.HasPrefix(c, "Total") {
			t.Errorf("unexpected total column %q", c)
		}
	}
	// The bands appear in the Analyses tab's order.
	order := []string{"Repetitions words", "New words", "65–84% words", "85–99% words", "100% words", "101% words"}
	prev := -1
	for _, name := range order {
		i := col(t, h, name)
		if i <= prev {
			t.Errorf("%q is out of order", name)
		}
		prev = i
	}
}

func TestExportRows_SortedWithEveryBand(t *testing.T) {
	rows := mustTable(t, exportFixture()).Rows
	if len(rows) != 3 {
		t.Fatalf("rows: want 3, got %d", len(rows))
	}
	got := []string{rows[0].TargetLanguage + "/" + rows[0].File, rows[1].TargetLanguage + "/" + rows[1].File, rows[2].TargetLanguage + "/" + rows[2].File}
	want := []string{"de-DE/a.docx", "de-DE/b.docx", "fr-FR/a.docx"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d: want %s, got %s", i, want[i], got[i])
		}
	}

	h := mustTable(t, exportFixture()).header()
	nums := rows[0].numbers(false) // de-DE/a.docx
	val := func(name string) int64 { return nums[col(t, h, name)-2] }
	if v := val("101% words"); v != 50 {
		t.Errorf("101%% words: want 50, got %d", v)
	}
	if v := val("101% characters auto-approved"); v != 500 {
		t.Errorf("101%% characters auto-approved: want 500, got %d", v)
	}
	if v := val("85–99% words auto-approved"); v != 2 {
		t.Errorf("85–99%% words auto-approved: want 2, got %d", v)
	}
	if v := val("65–84% segments"); v != 1 {
		t.Errorf("65–84%% segments: want 1, got %d", v)
	}
	if len(nums) != 6*6 {
		t.Errorf("numbers per row: want 36, got %d", len(nums))
	}
}

// A row with stored fuzzy bands exports one column group per band, from the
// lowest up, with the band's own numbers; the fixed 85–99% and 65–84%
// columns of the row are not read.
func TestExportRows_StoredFuzzyBands(t *testing.T) {
	bands := []analysisbands.Band{
		{Min: 95, Max: 99, Segments: 1, Words: 11, Characters: 111, WordsAutoApproved: 5},
		{Min: 75, Max: 94, Segments: 2, Words: 22, Characters: 222},
		{Min: 50, Max: 74, Segments: 3, Words: 33, Characters: 333, SegmentsAutoApproved: 3},
	}
	raw, err := json.Marshal(bands)
	if err != nil {
		t.Fatal(err)
	}
	table := mustTable(t, []db.JobAnalysis{{JobNameSnapshot: "a.docx", TargetLanguage: "de-DE",
		FuzzyBands: raw, Tm8599Words: 999, NewWords: 4}})
	h := table.header()
	if len(h) != 2+7*6 {
		t.Fatalf("columns: want 44, got %d", len(h))
	}
	order := []string{"Repetitions words", "New words", "50–74% words", "75–94% words", "95–99% words", "100% words", "101% words"}
	prev := -1
	for _, name := range order {
		i := col(t, h, name)
		if i <= prev {
			t.Errorf("%q is out of order", name)
		}
		prev = i
	}
	for _, c := range h {
		if strings.HasPrefix(c, "85–99%") || strings.HasPrefix(c, "65–84%") {
			t.Errorf("unexpected fixed-band column %q", c)
		}
	}
	nums := table.Rows[0].numbers(false)
	val := func(name string) int64 { return nums[col(t, h, name)-2] }
	for name, want := range map[string]int64{
		"95–99% words": 11, "95–99% words auto-approved": 5, "75–94% characters": 222,
		"50–74% segments auto-approved": 3, "New words": 4,
	} {
		if v := val(name); v != want {
			t.Errorf("%s: want %d, got %d", name, want, v)
		}
	}
}

// Rows of one analysis with different fuzzy bands cannot share a header.
func TestExportRows_MixedBandsRefused(t *testing.T) {
	raw, err := json.Marshal([]analysisbands.Band{{Min: 90, Max: 99}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exportRows([]db.JobAnalysis{{FuzzyBands: raw}, {}}, nil); err == nil {
		t.Fatal("want an error for rows with different fuzzy bands")
	}
}

func TestWriteCSV_BOMHeaderAndRowsNoTotals(t *testing.T) {
	var buf bytes.Buffer
	if err := writeCSV(&buf, mustTable(t, exportFixture())); err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(buf.Bytes(), []byte("\xEF\xBB\xBF")) {
		t.Fatalf("missing UTF-8 BOM")
	}
	records, err := csv.NewReader(bytes.NewReader(buf.Bytes()[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 4 {
		t.Fatalf("lines: want header + 3 rows (no totals), got %d", len(records))
	}
	if strings.Join(records[0], ",") != strings.Join(mustTable(t, exportFixture()).header(), ",") {
		t.Errorf("header mismatch: %v", records[0])
	}
	i := col(t, records[0], "101% words")
	if records[1][0] != "a.docx" || records[1][1] != "de-DE" || records[1][i] != "50" {
		t.Errorf("first row: want a.docx/de-DE/50, got %s/%s/%s", records[1][0], records[1][1], records[1][i])
	}
	if len(records[1]) != 38 {
		t.Errorf("fields per line: want 38, got %d", len(records[1]))
	}
}

func TestWriteCSV_FormulaLikeNamesAreText(t *testing.T) {
	rows := mustTable(t, []db.JobAnalysis{{JobNameSnapshot: "=HYPERLINK(\"x\")", TargetLanguage: "de"}, {JobNameSnapshot: "@sum.txt", TargetLanguage: "de"}})
	var buf bytes.Buffer
	if err := writeCSV(&buf, rows); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(bytes.NewReader(buf.Bytes()[3:])).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range records[1:] {
		if !strings.HasPrefix(r[0], "'") {
			t.Errorf("file %q is not escaped", r[0])
		}
	}
	if httputil.CSVText("plain-name.txt") != "plain-name.txt" {
		t.Errorf("a normal name must stay unchanged")
	}
}

func TestWriteXLSX_LanguagesSeparatedByABlankRowAndAboutSheet(t *testing.T) {
	a := db.Analysis{
		Name:           "Quote batch",
		SourceLanguage: "en",
		CreatedAt:      pgtype.Timestamptz{Time: time.Date(2026, 10, 1, 9, 30, 0, 0, time.UTC), Valid: true},
		CompletedAt:    pgtype.Timestamptz{Time: time.Date(2026, 10, 1, 9, 31, 0, 0, time.UTC), Valid: true},
	}
	var buf bytes.Buffer
	if err := writeXLSX(&buf, a, mustTable(t, exportFixture()), time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if sheets := f.GetSheetList(); len(sheets) != 2 || sheets[0] != "Analysis" || sheets[1] != "About" {
		t.Fatalf("sheets: want [Analysis About], got %v", sheets)
	}
	rows, err := f.GetRows("Analysis")
	if err != nil {
		t.Fatal(err)
	}
	// header, de a, de b, blank, fr a — no total rows, no blank after the last.
	if len(rows) != 5 {
		t.Fatalf("rows: want 5, got %d: %v", len(rows), rows)
	}
	want := [][2]string{{"a.docx", "de-DE"}, {"b.docx", "de-DE"}, {"", ""}, {"a.docx", "fr-FR"}}
	for i, w := range want {
		r := append(rows[i+1], "", "")
		if r[0] != w[0] || r[1] != w[1] {
			t.Errorf("row %d: want %v, got %v", i+2, w, r[:2])
		}
	}
	if len(rows[3]) != 0 {
		t.Errorf("row 4 should be empty, got %v", rows[3])
	}
	for _, r := range rows {
		if len(r) > 0 && r[0] == "Total" {
			t.Errorf("unexpected total row: %v", r)
		}
	}
	tw := col(t, rows[0], "101% words")
	if rows[1][tw] != "50" {
		t.Errorf("de-DE a.docx 101%% words: want 50, got %s", rows[1][tw])
	}

	// Numbers are number cells, not text. excelize leaves the type of a
	// number cell unset (Excel's default is numeric).
	cell, err := excelize.CoordinatesToCellName(tw+1, 2)
	if err != nil {
		t.Fatal(err)
	}
	typ, err := f.GetCellType("Analysis", cell)
	if err != nil {
		t.Fatal(err)
	}
	if typ == excelize.CellTypeSharedString || typ == excelize.CellTypeInlineString {
		t.Errorf("number cell %s: want a number, got a text cell (type %v)", cell, typ)
	}

	about, err := f.GetRows("About")
	if err != nil {
		t.Fatal(err)
	}
	if about[0][1] != "Quote batch" || about[1][1] != "en" || about[4][1] != "2026-10-19 12:00 UTC" {
		t.Errorf("about sheet: %v", about)
	}
}

// A header fits its column when it fits on the lines the header row has room
// for: one line unless the cell wraps, and then every word must fit the
// column's width on its own. Widths are in characters of the default font,
// less one for the cell's padding; a line of 11pt text needs 15 points.
func headerFits(text string, width float64, wrap bool, rowHeight float64) bool {
	room := int(width) - 1
	if !wrap {
		return len([]rune(text)) <= room
	}
	lines, line := 1, 0
	for _, w := range strings.Fields(text) {
		n := len([]rune(w))
		if n > room {
			return false
		}
		switch {
		case line == 0:
			line = n
		case line+1+n <= room:
			line += 1 + n
		default:
			lines++
			line = n
		}
	}
	return float64(lines)*15 <= rowHeight
}

func TestWriteXLSX_EveryHeaderFitsItsColumn(t *testing.T) {
	var buf bytes.Buffer
	if err := writeXLSX(&buf, db.Analysis{}, mustTable(t, exportFixture()), time.Now()); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	height, err := f.GetRowHeight("Analysis", 1)
	if err != nil {
		t.Fatal(err)
	}
	for i, h := range mustTable(t, exportFixture()).header() {
		col, err := excelize.ColumnNumberToName(i + 1)
		if err != nil {
			t.Fatal(err)
		}
		width, err := f.GetColWidth("Analysis", col)
		if err != nil {
			t.Fatal(err)
		}
		styleID, err := f.GetCellStyle("Analysis", col+"1")
		if err != nil {
			t.Fatal(err)
		}
		style, err := f.GetStyle(styleID)
		if err != nil {
			t.Fatal(err)
		}
		wrap := style.Alignment != nil && style.Alignment.WrapText
		if !headerFits(h, width, wrap, height) {
			t.Errorf("%s1 %q does not fit: width %.0f, wrap %v, row height %.0f", col, h, math.Round(width), wrap, height)
		}
	}
}

func TestWriteXLSX_FormulaLikeNameStaysText(t *testing.T) {
	var buf bytes.Buffer
	rows := mustTable(t, []db.JobAnalysis{{JobNameSnapshot: "=1+1", TargetLanguage: "de"}})
	if err := writeXLSX(&buf, db.Analysis{}, rows, time.Now()); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	formula, err := f.GetCellFormula("Analysis", "A2")
	if err != nil {
		t.Fatal(err)
	}
	if formula != "" {
		t.Errorf("A2 holds a formula %q; want plain text", formula)
	}
	if v, _ := f.GetCellValue("Analysis", "A2"); v != "=1+1" {
		t.Errorf("A2: want the name as text, got %q", v)
	}
}

func TestExportFilename(t *testing.T) {
	at := time.Date(2026, 10, 19, 23, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		f    ExportFormat
		want string
	}{
		{"Analysis 2026-10-01", exportCSV, "Analysis 2026-10-01 2026-10-19.csv"},
		{"a/b: c?", exportXLSX, "a-b- c- 2026-10-19.xlsx"},
		{"   ", exportCSV, "analysis 2026-10-19.csv"},
	}
	for _, c := range cases {
		if got := exportFilename(c.name, c.f, at); got != c.want {
			t.Errorf("exportFilename(%q): want %q, got %q", c.name, c.want, got)
		}
	}
}

func TestParseExportFormat(t *testing.T) {
	for _, s := range []string{"csv", "xlsx"} {
		if _, ok := parseExportFormat(s); !ok {
			t.Errorf("%q should be accepted", s)
		}
	}
	for _, s := range []string{"", "CSV", "xls", "pdf"} {
		if _, ok := parseExportFormat(s); ok {
			t.Errorf("%q should be rejected", s)
		}
	}
}

// An analysis run with weights adds each band's weighted words; one run
// before weights applied keeps the six columns per band.
func TestExportRows_WeightedWordsWhenTheAnalysisHasWeights(t *testing.T) {
	raw, err := json.Marshal([]analysisbands.Band{
		{Min: 95, Max: 99, Words: 10, WeightPct: 20, WeightedWords: 2},
		{Min: 75, Max: 94, Words: 10, WeightPct: 60, WeightedWords: 6, WeightedWordsAutoApproved: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	rows := []db.JobAnalysis{{JobNameSnapshot: "a.docx", TargetLanguage: "de",
		NewWords: 10, NewWeightedWords: 8, NewWeightedWordsAutoApproved: 2, FuzzyBands: raw}}
	table, err := exportRows(rows, &analysisbands.Setup{Repetitions: 10, TM100: 5, TM101: 0, New: 80, QE: 25})
	if err != nil {
		t.Fatal(err)
	}
	h := table.header()
	if len(h) != 2+6*8 {
		t.Fatalf("columns: want 50, got %d", len(h))
	}
	n := append([]int64{0, 0}, table.Rows[0].numbers(true)...)
	for name, want := range map[string]int64{
		"New weighted words (80%)":            8,
		"New weighted words auto-approved":    2,
		"95–99% weighted words (20%)":         2,
		"75–94% weighted words (60%)":         6,
		"75–94% weighted words auto-approved": 1,
		"101% weighted words (0%)":            0,
		"Repetitions weighted words (10%)":    0,
	} {
		if got := n[col(t, h, name)]; got != want {
			t.Errorf("%s: want %d, got %d", name, want, got)
		}
	}
}

// The About sheet names the weights the analysis applied; QE approved is not one.
func TestWriteXLSX_AboutSheetNamesTheWeights(t *testing.T) {
	setup, err := json.Marshal(analysisbands.Setup{Repetitions: 10, TM101: 0, TM100: 5,
		Fuzzy: []analysisbands.FuzzyWeight{{Min: 90, WeightPct: 30}, {Min: 70, WeightPct: 60}}, New: 100, QE: 20})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := writeXLSX(&buf, db.Analysis{AnalysisBands: setup}, mustTable(t, exportFixture()), time.Now()); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&buf)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := f.GetCellValue(sheetAbout, "B6")
	if err != nil {
		t.Fatal(err)
	}
	want := "Repetitions 10%, New 100%, 70–89% 60%, 90–99% 30%, 100% 5%, 101% 0%"
	if got != want {
		t.Errorf("weights: want %q, got %q", want, got)
	}
}
