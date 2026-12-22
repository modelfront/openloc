package mcp_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"openloc/internal/file"
)

// attach_uploaded_file and upload_text_file refuse a MadCap Flare file with
// tracked changes and say how to take it; tracked_changes=accept takes it,
// and any other value is refused.
func TestIntegrationMCPFlareTrackedChanges(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	topic, err := os.ReadFile("../parser/testdata/flare/tracked-changes.htm")
	if err != nil {
		t.Fatal(err)
	}
	attach := func(extra map[string]any) (bool, string) {
		args := map[string]any{"project_id": f.projectA.ID, "upload_id": stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "Install.htm", topic)}
		for k, v := range extra {
			args[k] = v
		}
		return callTool(t, s, "openloc_attach_uploaded_file", args, nil)
	}

	if isErr, text := attach(nil); !isErr || !strings.Contains(text, "tracked_changes=accept") {
		t.Errorf("without tracked_changes: isErr=%v %q, want a refusal naming tracked_changes=accept", isErr, text)
	}
	if isErr, _ := attach(map[string]any{"tracked_changes": "reject"}); !isErr {
		t.Error("tracked_changes=reject was taken")
	}
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM files WHERE project_id = $1 AND name = 'Install.htm'`, f.projectA.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("refused attaches stored %d file(s)", n)
	}
	if isErr, text := attach(map[string]any{"tracked_changes": "accept"}); isErr {
		t.Errorf("tracked_changes=accept: %q, want the file", text)
	}

	upload := func(name string, extra map[string]any) (bool, string) {
		args := map[string]any{"project_id": f.projectA.ID, "filename": name, "content": string(topic)}
		for k, v := range extra {
			args[k] = v
		}
		return callTool(t, s, "openloc_upload_text_file", args, nil)
	}
	if isErr, text := upload("Pump.htm", nil); !isErr || !strings.Contains(text, "tracked_changes=accept") {
		t.Errorf("text upload without tracked_changes: isErr=%v %q, want a refusal naming tracked_changes=accept", isErr, text)
	}
	if isErr, _ := upload("Pump.htm", map[string]any{"tracked_changes": "reject"}); !isErr {
		t.Error("text upload with tracked_changes=reject was taken")
	}
	if isErr, text := upload("Pump.htm", map[string]any{"tracked_changes": "accept"}); isErr {
		t.Errorf("text upload with tracked_changes=accept: %q, want the file", text)
	}
}
