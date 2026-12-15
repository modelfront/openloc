package analysis

import (
	"encoding/csv"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// A saved analysis as a spreadsheet: one row per file × target language, and
// for every band its segments, words and characters, and its weighted words
// when the analysis ran with weights, each with its auto-approved subset. CSV and XLSX carry the same rows; XLSX leaves an
// empty row between target languages so each language reads as its own block.

// ExportFormat is an analysis export's file type, csv or xlsx.
type ExportFormat string

const (
	exportCSV  ExportFormat = "csv"
	exportXLSX ExportFormat = "xlsx"
)

func parseExportFormat(s string) (ExportFormat, bool) {
	switch f := ExportFormat(s); f {
	case exportCSV, exportXLSX:
		return f, true
	}
	return "", false
}

func (f ExportFormat) contentType() string {
	if f == exportXLSX {
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	}
	return "text/csv; charset=utf-8"
}

// bandCounts is one band's numbers for one row, in column order.
type bandCounts struct {
	Segments, SegmentsAutoApproved           int64
	Words, WordsAutoApproved                 int64
	Characters, CharactersAutoApproved       int64
	WeightedWords, WeightedWordsAutoApproved int64
}

func (c bandCounts) values(weighted bool) []int64 {
	out := []int64{c.Segments, c.SegmentsAutoApproved, c.Words, c.WordsAutoApproved, c.Characters, c.CharactersAutoApproved}
	if weighted {
		out = append(out, c.WeightedWords, c.WeightedWordsAutoApproved)
	}
	return out
}

var bandColumnSuffixes = []string{
	"segments", "segments auto-approved",
	"words", "words auto-approved",
	"characters", "characters auto-approved",
}

var weightedColumnSuffixes = []string{"weighted words", "weighted words auto-approved"}

func columnSuffixes(weighted bool) []string {
	if weighted {
		return slices.Concat(bandColumnSuffixes, weightedColumnSuffixes)
	}
	return bandColumnSuffixes
}

func counts(seg, segAA, words, wordsAA, chars, charsAA, weighted, weightedAA int32) bandCounts {
	return bandCounts{int64(seg), int64(segAA), int64(words), int64(wordsAA), int64(chars), int64(charsAA), int64(weighted), int64(weightedAA)}
}

// exportTable is an export's band labels, in column order, and its rows.
// The bands are those of the Analyses tab (ANALYSIS_BANDS in
// web/src/api/analyses.ts): Repetitions, New, the fuzzy bands from the
// lowest up, 100%, 101%.
type exportTable struct {
	Labels []string
	Rows   []exportRow
	// Weighted adds each band's weighted words: the analysis ran with weights.
	Weighted bool
	// Weights is each band's weight, by label order, named in its weighted
	// words column; set only when Weighted.
	Weights []string
}

// exportRow is one file × target language. Bands holds one entry per label.
type exportRow struct {
	File           string
	TargetLanguage string
	Bands          []bandCounts
}

func (r exportRow) numbers(weighted bool) []int64 {
	out := make([]int64, 0, len(r.Bands)*len(columnSuffixes(weighted)))
	for _, b := range r.Bands {
		out = append(out, b.values(weighted)...)
	}
	return out
}

func (t exportTable) header() []string {
	h := []string{"File", "Target language"}
	for i, label := range t.Labels {
		for _, s := range columnSuffixes(t.Weighted) {
			if s == weightedColumnSuffixes[0] && i < len(t.Weights) {
				s += " (" + t.Weights[i] + ")"
			}
			h = append(h, label+" "+s)
		}
	}
	return h
}

// bandLabels is the export's band labels for fuzzy, given highest first.
func bandLabels(fuzzy []analysisbands.Band) []string {
	labels := []string{"Repetitions", "New"}
	for i := len(fuzzy) - 1; i >= 0; i-- {
		labels = append(labels, fuzzy[i].Label())
	}
	return append(labels, "100%", "101%")
}

// bandWeights is each band's weight in bandLabels order.
func bandWeights(s analysisbands.Setup, fuzzy []analysisbands.Band) []string {
	pct := func(w int32) string { return strconv.Itoa(int(w)) + "%" }
	weights := []string{pct(s.Repetitions), pct(s.New)}
	for i := len(fuzzy) - 1; i >= 0; i-- {
		weights = append(weights, pct(fuzzy[i].WeightPct))
	}
	return append(weights, pct(s.TM100), pct(s.TM101))
}

// exportRows turns the breakdown rows into an export table, sorted by target
// language, then file name, so two downloads of one analysis match line for
// line. Every row of one analysis has the same fuzzy bands. setup is the
// weights the analysis ran with; nil for one run before weights applied.
func exportRows(breakdowns []db.JobAnalysis, setup *analysisbands.Setup) (exportTable, error) {
	t := exportTable{Rows: make([]exportRow, 0, len(breakdowns)), Weighted: setup != nil}
	for i, b := range breakdowns {
		fuzzy, err := analysisbands.Of(b)
		if err != nil {
			return exportTable{}, err
		}
		labels := bandLabels(fuzzy)
		if i == 0 {
			t.Labels = labels
			if setup != nil {
				t.Weights = bandWeights(*setup, fuzzy)
			}
		} else if !slices.Equal(labels, t.Labels) {
			return exportTable{}, fmt.Errorf("breakdown %d has other fuzzy bands than breakdown %d", b.ID, breakdowns[0].ID)
		}
		bands := []bandCounts{
			counts(b.RepetitionsSegments, b.RepetitionsSegmentsAutoApproved, b.RepetitionsWords, b.RepetitionsWordsAutoApproved, b.RepetitionsCharacters, b.RepetitionsCharactersAutoApproved, b.RepetitionsWeightedWords, b.RepetitionsWeightedWordsAutoApproved),
			counts(b.NewSegments, b.NewSegmentsAutoApproved, b.NewWords, b.NewWordsAutoApproved, b.NewCharacters, b.NewCharactersAutoApproved, b.NewWeightedWords, b.NewWeightedWordsAutoApproved),
		}
		for j := len(fuzzy) - 1; j >= 0; j-- {
			f := fuzzy[j]
			bands = append(bands, counts(f.Segments, f.SegmentsAutoApproved, f.Words, f.WordsAutoApproved, f.Characters, f.CharactersAutoApproved, f.WeightedWords, f.WeightedWordsAutoApproved))
		}
		bands = append(bands,
			counts(b.Tm100Segments, b.Tm100SegmentsAutoApproved, b.Tm100Words, b.Tm100WordsAutoApproved, b.Tm100Characters, b.Tm100CharactersAutoApproved, b.Tm100WeightedWords, b.Tm100WeightedWordsAutoApproved),
			counts(b.Tm101Segments, b.Tm101SegmentsAutoApproved, b.Tm101Words, b.Tm101WordsAutoApproved, b.Tm101Characters, b.Tm101CharactersAutoApproved, b.Tm101WeightedWords, b.Tm101WeightedWordsAutoApproved),
		)
		t.Rows = append(t.Rows, exportRow{File: b.JobNameSnapshot, TargetLanguage: b.TargetLanguage, Bands: bands})
	}
	if t.Labels == nil {
		t.Labels = bandLabels(nil)
	}
	sort.SliceStable(t.Rows, func(i, j int) bool {
		if t.Rows[i].TargetLanguage != t.Rows[j].TargetLanguage {
			return t.Rows[i].TargetLanguage < t.Rows[j].TargetLanguage
		}
		return t.Rows[i].File < t.Rows[j].File
	})
	return t, nil
}

// writeCSV writes a UTF-8 BOM (Excel reads a CSV without one as Latin-1),
// the header and one line per row.
func writeCSV(w io.Writer, t exportTable) error {
	if _, err := io.WriteString(w, "\uFEFF"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(t.header()); err != nil {
		return err
	}
	for _, r := range t.Rows {
		line := []string{httputil.CSVText(r.File), httputil.CSVText(r.TargetLanguage)}
		for _, n := range r.numbers(t.Weighted) {
			line = append(line, strconv.FormatInt(n, 10))
		}
		if err := cw.Write(line); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

const (
	sheetAnalysis = "Analysis"
	sheetAbout    = "About"
)

// writeXLSX writes two sheets: the table, with an empty row between target
// languages, and what the table is. Text goes in as text cells, never as
// formulas.
func writeXLSX(w io.Writer, a db.Analysis, t exportTable, exportedAt time.Time) (err error) {
	f := excelize.NewFile()
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	if err := f.SetSheetName("Sheet1", sheetAnalysis); err != nil {
		return err
	}
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return err
	}

	// The header wraps onto up to three lines ("Repetitions / characters /
	// auto-approved"), so the number columns only need the longest word.
	headerStyle, err := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true},
		Alignment: &excelize.Alignment{WrapText: true, Vertical: "top"},
	})
	if err != nil {
		return err
	}
	header := t.header()
	rows := t.Rows
	if err := f.SetSheetRow(sheetAnalysis, "A1", &header); err != nil {
		return err
	}
	if err := f.SetRowStyle(sheetAnalysis, 1, 1, headerStyle); err != nil {
		return err
	}
	if err := f.SetRowHeight(sheetAnalysis, 1, 3*15); err != nil {
		return err
	}
	line := 2
	for i, r := range rows {
		if i > 0 && r.TargetLanguage != rows[i-1].TargetLanguage {
			line++
		}
		cells := []any{r.File, r.TargetLanguage}
		for _, n := range r.numbers(t.Weighted) {
			cells = append(cells, n)
		}
		cell, err := excelize.CoordinatesToCellName(1, line)
		if err != nil {
			return err
		}
		if err := f.SetSheetRow(sheetAnalysis, cell, &cells); err != nil {
			return err
		}
		line++
	}
	if err := f.SetPanes(sheetAnalysis, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return err
	}
	if err := f.SetColWidth(sheetAnalysis, "A", "A", 40); err != nil {
		return err
	}
	if err := f.SetColWidth(sheetAnalysis, "B", "B", 16); err != nil {
		return err
	}
	last, err := excelize.ColumnNumberToName(len(header))
	if err != nil {
		return err
	}
	if err := f.SetColWidth(sheetAnalysis, "C", last, 15); err != nil {
		return err
	}

	if err := writeAboutSheet(f, a, exportedAt, bold); err != nil {
		return err
	}
	return f.Write(w)
}

func writeAboutSheet(f *excelize.File, a db.Analysis, exportedAt time.Time, bold int) error {
	if _, err := f.NewSheet(sheetAbout); err != nil {
		return err
	}
	completed := ""
	if a.CompletedAt.Valid {
		completed = formatUTC(a.CompletedAt.Time)
	}
	about := [][2]string{
		{"Analysis", a.Name},
		{"Source language", a.SourceLanguage},
		{"Created", formatUTC(a.CreatedAt.Time)},
		{"Completed", completed},
		{"Exported", formatUTC(exportedAt)},
	}
	if a.AnalysisBands != nil {
		setup, err := analysisbands.Parse(a.AnalysisBands)
		if err != nil {
			return err
		}
		about = append(about, [2]string{"Weights", setup.DescribeApplied()})
	}
	for i, kv := range about {
		row := []any{kv[0], kv[1]}
		if err := f.SetSheetRow(sheetAbout, fmt.Sprintf("A%d", i+1), &row); err != nil {
			return err
		}
	}
	if err := f.SetColStyle(sheetAbout, "A", bold); err != nil {
		return err
	}
	if err := f.SetColWidth(sheetAbout, "A", "A", 18); err != nil {
		return err
	}
	return f.SetColWidth(sheetAbout, "B", "B", 60)
}

func formatUTC(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

var unsafeFilenameChars = regexp.MustCompile(`[\\/:*?"<>|]+`)

// exportFilename is "<analysis name> <yyyy-mm-dd>.<ext>": dated so two
// downloads do not collide and the file says when it was taken.
func exportFilename(name string, f ExportFormat, now time.Time) string {
	safe := strings.Join(strings.Fields(unsafeFilenameChars.ReplaceAllString(name, "-")), " ")
	if r := []rune(safe); len(r) > 100 {
		safe = strings.TrimSpace(string(r[:100]))
	}
	if safe == "" {
		safe = "analysis"
	}
	return fmt.Sprintf("%s %s.%s", safe, now.UTC().Format("2006-01-02"), f)
}
