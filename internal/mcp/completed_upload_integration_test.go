package mcp_test

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/file"
)

// The MCP tools that add a file refuse a completed project with a plain
// message, and add nothing.
func TestIntegrationMCPUploadRefusedOnCompletedProject(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	ctx := context.Background()
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	if _, err := f.pool.Exec(ctx, `UPDATE projects SET status = 'completed' WHERE id = $1`, f.projectA.ID); err != nil {
		t.Fatal(err)
	}
	upload := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "late.txt", []byte("Too late\n"))
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"openloc_upload_text_file", map[string]any{"project_id": f.projectA.ID, "filename": "late.txt", "content": "Too late"}},
		{"openloc_attach_uploaded_file", map[string]any{"project_id": f.projectA.ID, "upload_id": upload}},
	} {
		isErr, text := callTool(t, s, c.tool, c.args, nil)
		if !isErr || !strings.Contains(text, "completed") {
			t.Errorf("%s on a completed project: isErr=%v %q, want a refusal that says it is completed", c.tool, isErr, text)
		}
	}
	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM files WHERE project_id = $1 AND name = 'late.txt'`, f.projectA.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("a completed project got %d file(s)", n)
	}
}
