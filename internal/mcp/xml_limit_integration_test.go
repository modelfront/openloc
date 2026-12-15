package mcp_test

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/file"
)

const limitStrings = `<strings>
  <string id="save"><text>Save the file. Then close it.</text><maxlen>30</maxlen></string>
  <string id="cancel"><text>Cancel. Or go back.</text></string>
</strings>`

// segmentLimits lists a file's segments as source=limit, in order; a segment
// without a limit has 0.
func segmentLimits(t *testing.T, f *fixture, fileID int64) string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT source_text || '=' || COALESCE(max_length, 0) FROM segments WHERE file_id = $1 ORDER BY position`, fileID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var kv string
		if err := rows.Scan(&kv); err != nil {
			t.Fatal(err)
		}
		got = append(got, kv)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(got, "|")
}

const (
	limitStringsWhole = "Save the file. Then close it.=30|Cancel.=0|Or go back.=0"
	limitStringsSplit = "Save the file.=0|Then close it.=0|30=0|Cancel.=0|Or go back.=0"
)

// openloc_attach_uploaded_file takes the same character limit answer as the
// upload form: the tag is the limit of the text next to it, never a segment.
func TestIntegrationMCPAttachXMLWithLimit(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	upload := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "strings.xml", []byte(limitStrings))
	var attached struct {
		File fileOut `json:"file"`
	}
	if isErr, text := callTool(t, s, "openloc_attach_uploaded_file", map[string]any{
		"project_id": f.projectA.ID, "upload_id": upload, "xml_limit": map[string]any{"kind": "tag", "name": "maxlen"},
	}, &attached); isErr {
		t.Fatalf("attach_uploaded_file: %s", text)
	}
	if got := segmentLimits(t, f, attached.File.ID); got != limitStringsWhole {
		t.Errorf("segments = %q, want %q", got, limitStringsWhole)
	}

	// The tool refuses an answer that is neither an attribute nor a tag.
	upload = stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "strings2.xml", []byte(limitStrings))
	isErr, text := callTool(t, s, "openloc_attach_uploaded_file", map[string]any{
		"project_id": f.projectA.ID, "upload_id": upload, "xml_limit": map[string]any{"kind": "xpath", "name": "maxlen"},
	}, nil)
	if !isErr || !strings.Contains(text, "in an attribute or in a tag") {
		t.Errorf("attach with an unknown kind = %v %q, want the kind refusal", isErr, text)
	}
}

// openloc_attach_uploaded_files applies each file's own answer.
func TestIntegrationMCPAttachXMLBatchLimitPerFile(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	limited := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "limited.xml", []byte(limitStrings))
	plain := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "plain.xml", []byte(limitStrings))

	var out attachedFilesOut
	if isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
		"project_id": f.projectA.ID,
		"files": []map[string]any{
			{"upload_id": limited, "xml_limit": map[string]any{"kind": "tag", "name": "maxlen"}},
			{"upload_id": plain},
		},
	}, &out); isErr || out.Added != 2 {
		t.Fatalf("attach_uploaded_files: %v %s %+v", isErr, text, out)
	}
	for i, want := range []string{limitStringsWhole, limitStringsSplit} {
		if got := segmentLimits(t, f, *out.Files[i].FileID); got != want {
			t.Errorf("file %d segments = %q, want %q", i, got, want)
		}
	}
}
