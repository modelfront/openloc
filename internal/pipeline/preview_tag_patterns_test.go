package pipeline

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/preview"
	"openloc/internal/preview/previewtest"
)

// markdownDefaultPatterns are the Markdown Default's tag patterns.
var markdownDefaultPatterns = []parser.TagPattern{
	{Name: "Template tag", Pattern: `\{%[\s\S]*?%\}`},
	{Name: "Template output", Pattern: `\{\{[\s\S]*?\}\}`},
	{Name: "HTML tag", Pattern: `</?[A-Za-z][A-Za-z0-9-]*(?:\s[^<>]*)?/?>`},
}

// chipMarkup is a chip in rich text; the text between chips is upper-cased
// for the translation.
var chipMarkup = regexp.MustCompile(`<[^>]*>`)

func upperOutsideChips(rich string) string {
	var b strings.Builder
	pos := 0
	for _, loc := range chipMarkup.FindAllStringIndex(rich, -1) {
		b.WriteString(strings.ToUpper(rich[pos:loc[0]]))
		b.WriteString(rich[loc[0]:loc[1]])
		pos = loc[1]
	}
	b.WriteString(strings.ToUpper(rich[pos:]))
	return b.String()
}

// patternPreviewService is previewService for a file read with tag patterns,
// stored with the filter snapshot that holds them; every segment is
// translated (upper case, chips kept).
func patternPreviewService(t *testing.T, format db.FileFormat, source string, patterns []parser.TagPattern) (*Service, []parser.Segment) {
	t.Helper()
	p, err := parser.GetParserWith(string(format), parser.ParseOptions{TagPatterns: patterns})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse([]byte(source))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	snapshot, err := json.Marshal(map[string]any{"format": string(format), "options": map[string]any{"inline_html": false, "tag_patterns": patterns}})
	if err != nil {
		t.Fatal(err)
	}
	mq := newMockQuerier()
	mq.addFileProject(previewFile, 1, nil, "en", []string{"fr"})
	f := mq.files[previewFile]
	f.Format, f.InlineHtml, f.FilterProfile = format, false, snapshot
	mq.files[previewFile] = f
	var rows []db.ListApprovedForExportRow
	for i, s := range segs {
		key, text := s.Key, strings.ToUpper(s.Text)
		row := db.ListApprovedForExportRow{SegmentID: int64(100 + i), SegmentKey: &key, SourceText: s.Text, Status: "draft", ActiveText: &text}
		if s.RichText != "" {
			rich, tr := s.RichText, upperOutsideChips(s.RichText)
			row.SourceRichText, row.ActiveRichText = &rich, &tr
		}
		rows = append(rows, row)
	}
	mq.approvedForExport[fileLangKey(previewFile, "fr")] = rows
	return NewService(mq, &passthroughTxRunner{q: mq}, memStorage([]byte(source))), segs
}

// The preview of a file read with tag patterns shows every segment marked,
// the code written back where its chip stands on both sides, and no chip
// markup. The Markdown preview leaves raw HTML out, so a <b> written back
// shows as the renderer's "raw HTML omitted" note.
func TestPreviewFile_TagPatternFiles(t *testing.T) {
	cases := []struct {
		name     string
		format   db.FileFormat
		source   string
		patterns []parser.TagPattern
		code     []string // code the output must hold on both sides
		omitted  int      // raw HTML tags the Markdown renderer leaves out
	}{
		{"markdown default", db.FileFormatMarkdown,
			"# Hello {{ site.name }}\n\nFirst {% if x %}sentence{% endif %}. Second <b>bold</b> one.\n\n- An {{ item }}\n",
			markdownDefaultPatterns, []string{"{{ site.name }}", "{% if x %}", "{% endif %}", "{{ item }}"}, 2},
		{"txt with a pattern", db.FileFormatTxt,
			"Press [OK] now & then.\nSecond [Cancel] line.\n",
			[]parser.TagPattern{{Pattern: `\[[^\]]+\]`}}, []string{"[OK]", "[Cancel]", "&amp;"}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			svc, segs := patternPreviewService(t, c.format, c.source, c.patterns)
			if len(segs) < 2 {
				t.Fatalf("parsed %d segments, want one per line or sentence", len(segs))
			}
			shown := map[preview.Side]map[int64]string{}
			for _, side := range []preview.Side{preview.SideTarget, preview.SideSource} {
				doc := renderPreview(t, svc, side)
				out := previewtest.Strip(doc.HTML)
				for _, code := range c.code {
					if !strings.Contains(out, code) {
						t.Errorf("%s: output lacks %q:\n%s", side, code, doc.HTML)
					}
				}
				if n := strings.Count(out, "raw HTML omitted"); n != c.omitted {
					t.Errorf("%s: %d raw HTML tags left out, want %d:\n%s", side, n, c.omitted, doc.HTML)
				}
				if strings.Contains(out, "x-pattern") || strings.Contains(out, "<x ") {
					t.Errorf("%s: chip markup leaked:\n%s", side, doc.HTML)
				}
				shown[side] = previewtest.Texts(doc.HTML)
				for i, s := range segs {
					if shown[side][int64(100+i)] == "" {
						t.Errorf("%s: segment %d (%q) is not marked:\n%s", side, i, s.Key, doc.HTML)
					}
				}
			}
			for i := range segs {
				id := int64(100 + i)
				tgt, src := shown[preview.SideTarget][id], shown[preview.SideSource][id]
				if tgt == src || !strings.Contains(tgt, strings.ToUpper(strings.Fields(src)[0])) {
					t.Errorf("segment %d: target shows %q, source %q; want the translation on the target side", i, tgt, src)
				}
			}
		})
	}
}
