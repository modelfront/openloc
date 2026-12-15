package mcp_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"openloc/internal/file"
	"openloc/internal/reviewdoc"
)

// A review file goes through the same tool as an XLIFF: the preview names it
// and the apply confirms the changed segment when asked; the export tool
// links to it and gives no text for it. Word and Excel alike.
func TestIntegrationMCPReviewFileRoundTrip(t *testing.T) {
	for _, format := range []reviewdoc.Format{reviewdoc.FormatDOCX, reviewdoc.FormatXLSX} {
		t.Run(string(format), func(t *testing.T) { mcpReviewFileRoundTrip(t, format) })
	}
}

func mcpReviewFileRoundTrip(t *testing.T, format reviewdoc.Format) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	ctx := context.Background()
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	var attached struct {
		File fileOut `json:"file"`
	}
	if isErr, text := callTool(t, s, "openloc_attach_uploaded_file", map[string]any{
		"project_id": f.projectA.ID, "upload_id": stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "doc.txt", []byte("Hello world\nGood night\n")),
	}, &attached); isErr {
		t.Fatalf("attach: %s", text)
	}
	fid := attached.File.ID
	var key string
	if err := f.pool.QueryRow(ctx, `SELECT segment_key FROM segments WHERE file_id = $1 ORDER BY position LIMIT 1`, fid).Scan(&key); err != nil {
		t.Fatal(err)
	}

	var dl struct {
		DownloadPath string `json:"download_path"`
		Filename     string `json:"filename"`
		ContentError string `json:"content_error"`
	}
	if isErr, text := callTool(t, s, "openloc_export_file", map[string]any{
		"file_id": fid, "target_language": "de", "format": string(format), "include_content": true,
	}, &dl); isErr {
		t.Fatalf("export: %s", text)
	}
	if !strings.Contains(dl.DownloadPath, "format="+string(format)) || dl.Filename != "doc_de_review."+format.Ext() || dl.ContentError == "" {
		t.Errorf("export link: %+v", dl)
	}

	// What the reviewer sends back: the first row translated.
	reviewed, err := format.Write(reviewdoc.Table{
		Meta: reviewdoc.Meta{FileID: fid, FileName: "doc.txt", SourceLanguage: "en", TargetLanguage: "de"},
		Rows: []reviewdoc.Row{{Number: "1", Key: key, SourceRich: "Hello world", TargetRich: "Hallo Welt"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{
		"file_id": fid, "target_language": "de", "confirm_changed": true, "reviewer": "Anna",
		"upload_id": stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "doc_de_review."+format.Ext(), reviewed),
	}
	var g guardedOut
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", args, &g); isErr {
		t.Fatalf("preview: %s", text)
	}
	if g.Preview == nil || !strings.Contains(g.Preview.Summary, "from the attached review file: 1 segment changes") ||
		!strings.Contains(strings.Join(g.Preview.Effects, " "), "Changed segments are confirmed") {
		t.Fatalf("preview: %+v", g.Preview)
	}

	var res struct {
		Applied bool `json:"applied"`
		Updated int  `json:"updated"`
	}
	if isErr, text := confirmedCall(t, s, "openloc_reimport_xliff", args, &res); isErr {
		t.Fatalf("confirm: %s", text)
	}
	var text, status, via string
	if err := f.pool.QueryRow(ctx, `
		SELECT COALESCE(t.active_text, ''), t.status::text, t.confirmed_via FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND s.segment_key = $2 AND t.target_language = 'de'`, fid, key).Scan(&text, &status, &via); err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.Updated != 1 || text != "Hallo Welt" || status != "approved" || via != "file_import" {
		t.Errorf("import: %+v; row %q %s via %s", res, text, status, via)
	}
}

// A segment someone approves between the preview and the confirmation is not
// overwritten: the confirmation carries the state the preview saw, and the
// import writes nothing when it changed.
func TestIntegrationMCPReviewImportRefusesAChangedTask(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	ctx := context.Background()
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	var attached struct {
		File fileOut `json:"file"`
	}
	if isErr, text := callTool(t, s, "openloc_attach_uploaded_file", map[string]any{
		"project_id": f.projectA.ID, "upload_id": stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "doc.txt", []byte("Hello world\nGood night\n")),
	}, &attached); isErr {
		t.Fatalf("attach: %s", text)
	}
	fid := attached.File.ID
	var key string
	if err := f.pool.QueryRow(ctx, `SELECT segment_key FROM segments WHERE file_id = $1 ORDER BY position LIMIT 1`, fid).Scan(&key); err != nil {
		t.Fatal(err)
	}
	docx, err := reviewdoc.WriteDOCX(reviewdoc.Table{
		Meta: reviewdoc.Meta{FileID: fid, FileName: "doc.txt", SourceLanguage: "en", TargetLanguage: "de"},
		Rows: []reviewdoc.Row{{Number: "1", Key: key, SourceRich: "Hello world", TargetRich: "Hallo Welt"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	args := map[string]any{
		"file_id": fid, "target_language": "de", "force": true,
		"upload_id": stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "doc_de_review.docx", docx),
	}
	var g guardedOut
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", args, &g); isErr || g.ConfirmToken == "" {
		t.Fatalf("preview: %s %+v", text, g)
	}

	// A reviewer in the editor approves the segment after the preview.
	tag, err := f.pool.Exec(ctx, `UPDATE translations t SET status = 'approved', active_text = 'Hallo, Welt'
		FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1 AND s.segment_key = $2 AND t.target_language = 'de'`, fid, key)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("approve the segment: %v, %d rows", err, tag.RowsAffected())
	}

	confirmed := map[string]any{"confirm_token": g.ConfirmToken}
	for k, v := range args {
		confirmed[k] = v
	}
	g = guardedOut{}
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", confirmed, &g); isErr || g.Status != "done" {
		t.Fatalf("confirm: %s %+v", text, g)
	}
	var res struct {
		Applied bool `json:"applied"`
		Stale   bool `json:"stale"`
	}
	if err := json.Unmarshal(g.Result, &res); err != nil {
		t.Fatal(err)
	}
	var text string
	if err := f.pool.QueryRow(ctx, `
		SELECT COALESCE(t.active_text, '') FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND s.segment_key = $2 AND t.target_language = 'de'`, fid, key).Scan(&text); err != nil {
		t.Fatal(err)
	}
	if res.Applied || !res.Stale || text != "Hallo, Welt" {
		t.Errorf("confirm after a new approval: %+v, text %q; want stale, not applied, the approved text kept", res, text)
	}
}
