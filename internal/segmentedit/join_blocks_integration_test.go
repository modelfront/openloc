package segmentedit_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/ptr"
)

// sidecarPara is one paragraph as the parser sidecar's /parse/docx returns it.
type sidecarPara struct {
	Key            string  `json:"key"`
	Text           string  `json:"text"`
	Position       int     `json:"position"`
	BlockContainer *string `json:"block_container,omitempty"`
	BlockStyle     string  `json:"block_style,omitempty"`
	BlockPrev      string  `json:"block_prev,omitempty"`
}

// sidecarWrite is what export sent the sidecar to write.
type sidecarWrite struct {
	Translations map[string]string
	Joins        []parser.BlockJoin
}

// fakeSidecar answers parses with paras and records each write.
func fakeSidecar(t *testing.T, paras []sidecarPara) *[]sidecarWrite {
	t.Helper()
	var writes []sidecarWrite
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/parse/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"segments": paras})
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var got sidecarWrite
		if err := json.Unmarshal([]byte(r.FormValue("translations")), &got.Translations); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if j := r.FormValue("joins"); j != "" {
			if err := json.Unmarshal([]byte(j), &got.Joins); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
		}
		writes = append(writes, got)
		_, _ = w.Write([]byte("docx"))
	}))
	old := parser.SidecarURL
	parser.SidecarURL = server.URL
	t.Cleanup(func() {
		parser.SidecarURL = old
		server.Close()
	})
	return &writes
}

func docxPara(pos int, key, text, container, style, prev string) sidecarPara {
	return sidecarPara{Key: key, Text: text, Position: pos, BlockContainer: &container, BlockStyle: style, BlockPrev: prev}
}

// A Word file whose scan broke "This is another test." over three
// paragraphs, the last of which goes on with a sentence of its own, under a
// heading and above a table of two cells.
func newOCRFixture(t *testing.T) (*fixture, *[]sidecarWrite) {
	t.Helper()
	writes := fakeSidecar(t, []sidecarPara{
		docxPara(0, "para:0", "Report", "body", "Heading1", ""),
		docxPara(1, "para:1", "This is", "body", "Normal", "para:0"),
		docxPara(2, "para:2", "another", "body", "Normal", "para:1"),
		docxPara(3, "para:3", "test. Next one.", "body", "Normal", "para:2"),
		docxPara(4, "para:4", "Left", "table:0:0:0", "Normal", ""),
		docxPara(5, "para:5", "Right", "table:0:0:1", "Normal", ""),
	})
	f := newFormatFixture(t, "scan.docx", db.FileFormatDocx, "docx", []fileSegment{
		{"para:0", "Report"}, {"para:1", "This is"}, {"para:2", "another"},
		{"para:3#1", "test."}, {"para:3#2", "Next one."}, {"para:4", "Left"}, {"para:5", "Right"},
	}, map[string][]string{
		"de": {"Bericht", "Das ist", "ein weiterer", "Test.", "Nächster.", "Links", "Rechts"},
	})
	return f, writes
}

// Rows of neighbour paragraphs join into one row under a range key over
// blocks; export writes the paragraphs as one: the joined translation, then
// the sentence the join left of the last paragraph, in the first paragraph,
// and the others removed.
func TestIntegrationJoin_AcrossParagraphs(t *testing.T) {
	f, writes := newOCRFixture(t)
	de := f.trs["de"]

	if rec := f.join(t, "de", de[1].ID, de[2].ID, de[3].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	idx := f.index(t, "de")
	if !slices.Equal(idx.Positions, []int32{0, 1, 4, 5, 6}) || idx.TranslationIDs[1] != de[1].ID {
		t.Fatalf("rows: positions %v translations %v", idx.Positions, idx.TranslationIDs)
	}
	joined := f.segment(t, idx.SegmentIDs[1])
	if joined.SourceText != "This is another test." || ptr.Deref(joined.ExportKey) != "para:1..para:3#1" {
		t.Errorf("joined row: %q export key %v", joined.SourceText, ptr.Deref(joined.ExportKey))
	}
	if got := ptr.Deref(f.translation(t, de[1].ID).ActiveText); got != "Das ist ein weiterer Test." {
		t.Errorf("joined target %q", got)
	}
	if stored, counted := f.counts(t, "de"); stored != counted {
		t.Errorf("stats %v, rows %v", stored, counted)
	}

	f.export(t, "de")
	if len(*writes) != 1 {
		t.Fatalf("sidecar writes = %d", len(*writes))
	}
	got := (*writes)[0]
	wantT := map[string]string{
		"para:0": "Bericht", "para:1": "Das ist ein weiterer Test. Nächster.",
		"para:4": "Links", "para:5": "Rechts",
	}
	if !mapsEqual(got.Translations, wantT) {
		t.Errorf("translations = %v, want %v", got.Translations, wantT)
	}
	if len(got.Joins) != 1 || got.Joins[0].Into != "para:1" ||
		!slices.Equal(got.Joins[0].From, []string{"para:2", "para:3"}) {
		t.Errorf("joins = %+v", got.Joins)
	}

	// The joined row joins on with the next sentence: one row over the
	// three paragraphs, written the same way.
	if rec := f.join(t, "de", de[1].ID, de[4].ID); rec.Code != http.StatusOK {
		t.Fatalf("second join: %d %s", rec.Code, rec.Body.String())
	}
	if got := f.segment(t, f.index(t, "de").SegmentIDs[1]); ptr.Deref(got.ExportKey) != "para:1..para:3#2" || got.SourceText != "This is another test. Next one." {
		t.Errorf("run over three paragraphs: %q %v", got.SourceText, ptr.Deref(got.ExportKey))
	}
	f.export(t, "de")
	if j := (*writes)[1].Joins; len(j) != 1 || !slices.Equal(j[0].From, []string{"para:2", "para:3"}) {
		t.Errorf("joins after the second join = %+v", j)
	}
}

// Sentences of one Word paragraph join as in any format: a range key of the
// paragraph, written over both sentences, with no paragraph removed.
func TestIntegrationJoin_SentencesOfOneWordParagraph(t *testing.T) {
	f, writes := newOCRFixture(t)
	de := f.trs["de"]

	if rec := f.join(t, "de", de[3].ID, de[4].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	joined := f.segment(t, f.index(t, "de").SegmentIDs[3])
	if joined.SourceText != "test. Next one." || ptr.Deref(joined.ExportKey) != "para:3#1-2" {
		t.Errorf("joined row: %q export key %v", joined.SourceText, ptr.Deref(joined.ExportKey))
	}
	f.export(t, "de")
	got := (*writes)[0]
	if got.Translations["para:3"] != "Test. Nächster." || len(got.Joins) != 0 {
		t.Errorf("write: para:3 = %q, joins %+v", got.Translations["para:3"], got.Joins)
	}
}

// Paragraphs that are not plain neighbours of one style never join.
func TestIntegrationJoin_AcrossParagraphsRefusals(t *testing.T) {
	f, _ := newOCRFixture(t)
	de := f.trs["de"]
	for name, pair := range map[string][2]int{
		"heading and body text": {0, 1},
		"body and table cell":   {4, 5},
		"two table cells":       {5, 6},
	} {
		rec := f.join(t, "de", de[pair[0]].ID, de[pair[1]].ID)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "join_other_unit") ||
			!strings.Contains(rec.Body.String(), "These paragraphs cannot be joined") {
			t.Errorf("%s: %d %s, want 400 join_other_unit saying why the paragraphs do not join", name, rec.Code, rec.Body.String())
		}
	}
	rec := f.join(t, "de", de[1].ID, de[3].ID)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "join_not_adjacent") {
		t.Errorf("skipping a row: %d %s, want 400 join_not_adjacent", rec.Code, rec.Body.String())
	}
}

// PDF text blocks join across a page break; the source and key cover both.
func TestIntegrationJoin_AcrossPDFPages(t *testing.T) {
	fakeSidecar(t, []sidecarPara{
		{Key: "page:0:block:0", Text: "This is", Position: 0},
		{Key: "page:1:block:0", Text: "another test.", Position: 1},
	})
	f := newFormatFixture(t, "scan.pdf", db.FileFormatPdf, "pdf", []fileSegment{
		{"page:0:block:0", "This is"}, {"page:1:block:0", "another test."},
	}, map[string][]string{"de": {"Das ist", "ein weiterer Test."}})
	de := f.trs["de"]

	if rec := f.join(t, "de", de[0].ID, de[1].ID); rec.Code != http.StatusOK {
		t.Fatalf("join: %d %s", rec.Code, rec.Body.String())
	}
	got := f.segment(t, f.index(t, "de").SegmentIDs[0])
	if got.SourceText != "This is another test." || ptr.Deref(got.ExportKey) != "page:0:block:0..page:1:block:0" {
		t.Errorf("joined row: %q %v", got.SourceText, ptr.Deref(got.ExportKey))
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// A dry run answers as the join would, and changes nothing: the editor asks
// it before warning about a join of two paragraphs.
func TestIntegrationJoin_DryRun(t *testing.T) {
	f, _ := newOCRFixture(t)
	de := f.trs["de"]
	before := f.index(t, "de")
	dryRun := func(ids ...int64) *httptest.ResponseRecorder {
		rows := make([]map[string]any, len(ids))
		for i, id := range ids {
			rows[i] = map[string]any{"translation_id": id, "expected_updated_at": f.translation(t, id).UpdatedAt.Time}
		}
		return f.post(t, "de", "join", map[string]any{"rows": rows, "dry_run": true})
	}

	if rec := dryRun(de[1].ID, de[2].ID); rec.Code != http.StatusOK {
		t.Fatalf("dry run of a join that may go: %d %s", rec.Code, rec.Body.String())
	}
	if rec := dryRun(de[0].ID, de[1].ID); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "These paragraphs cannot be joined") {
		t.Errorf("dry run of a heading with body text: %d %s, want the refusal", rec.Code, rec.Body.String())
	}
	if after := f.index(t, "de"); !slices.Equal(after.Positions, before.Positions) || !slices.Equal(after.TranslationIDs, before.TranslationIDs) {
		t.Errorf("a dry run changed the job: positions %v -> %v", before.Positions, after.Positions)
	}
	if got := f.translation(t, de[2].ID); got.ID != de[2].ID {
		t.Errorf("a dry run removed a row's translation")
	}
}
