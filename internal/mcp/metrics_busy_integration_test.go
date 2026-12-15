package mcp_test

import (
	"strings"
	"testing"
	"time"

	"openloc/internal/file"
	"openloc/internal/metrics"
	"openloc/internal/parser"
)

// A metric query that finds every slot taken tells the assistant to try
// again, instead of the generic "failed; the error has been logged".
func TestIntegrationMCPQueryMetricsBusyAsksToRetry(t *testing.T) {
	f := newFixture(t)
	owner := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	args := map[string]any{
		"measure": "words_processed",
		"from":    time.Now().AddDate(0, 0, -7).Format("2006-01-02"),
		"to":      time.Now().AddDate(0, 0, 1).Format("2006-01-02"),
	}

	release := metrics.HoldSlotsForTesting(f.pool, 50*time.Millisecond)
	defer release()
	if isErr, text := callTool(t, owner, "openloc_query_metrics", args, nil); !isErr || !strings.Contains(text, metrics.BusyMessage) {
		t.Errorf("query_metrics with every slot taken = (%v, %q), want an error with the busy message", isErr, text)
	}

	release()
	if isErr, text := callTool(t, owner, "openloc_query_metrics", args, nil); isErr {
		t.Errorf("query_metrics after the slots free up: %s", text)
	}
}

// An XML file read while the server is busy with other large files tells the
// assistant to try again.
func TestIntegrationMCPReadUploadedFileBusyAsksToRetry(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	s := connect(t, f.url, f.tokenA)
	uploadID := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "guide.xml", []byte("<r><p>Use the formal you.</p></r>"))
	args := map[string]any{"upload_id": uploadID}

	release := parser.HoldParseBudgetForTesting(50 * time.Millisecond)
	defer release()
	if isErr, text := callTool(t, s, "openloc_read_uploaded_file", args, nil); !isErr || !strings.Contains(text, "Try again in a moment") {
		t.Errorf("read_uploaded_file while busy = (%v, %q), want an error asking to try again", isErr, text)
	}

	release()
	var out uploadTextOut
	if isErr, text := callTool(t, s, "openloc_read_uploaded_file", args, &out); isErr || !strings.Contains(out.Text, "Use the formal you.") {
		t.Errorf("read_uploaded_file after = (%v, %q, %+v)", isErr, text, out)
	}
}

// An XML file exported as content while the server is busy with other large
// files tells the assistant to try again.
func TestIntegrationMCPExportFileContentBusyAsksToRetry(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	var added struct {
		File struct {
			ID int64 `json:"id"`
		} `json:"file"`
	}
	if isErr, text := callTool(t, s, "openloc_upload_text_file", map[string]any{
		"project_id": f.projectA.ID, "filename": "guide.xml", "content": "<r><p>Use the formal you.</p></r>",
	}, &added); isErr {
		t.Fatalf("upload: %s", text)
	}
	args := map[string]any{"file_id": added.File.ID, "target_language": "de", "include_content": true}

	release := parser.HoldParseBudgetForTesting(50 * time.Millisecond)
	defer release()
	if isErr, text := callTool(t, s, "openloc_export_file", args, nil); !isErr || !strings.Contains(text, "Try again in a moment") {
		t.Errorf("export_file while busy = (%v, %q), want an error asking to try again", isErr, text)
	}

	release()
	var out struct {
		Content string `json:"content"`
	}
	if isErr, text := callTool(t, s, "openloc_export_file", args, &out); isErr || !strings.Contains(out.Content, "Use the formal you.") {
		t.Errorf("export_file after = (%v, %q, %+v)", isErr, text, out)
	}
}

// Adding an XML file through either upload tool while the server is busy
// with other large files tells the assistant to try again.
func TestIntegrationMCPUploadToolsBusyAskToRetry(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	xml := "<r><p>Use the formal you.</p></r>"
	uploadID := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "staged.xml", []byte(xml))
	calls := []struct {
		tool string
		args map[string]any
	}{
		{"openloc_upload_text_file", map[string]any{"project_id": f.projectA.ID, "filename": "guide.xml", "content": xml}},
		{"openloc_attach_uploaded_file", map[string]any{"project_id": f.projectA.ID, "upload_id": uploadID}},
	}

	release := parser.HoldParseBudgetForTesting(50 * time.Millisecond)
	defer release()
	for _, c := range calls {
		if isErr, text := callTool(t, s, c.tool, c.args, nil); !isErr || !strings.Contains(text, "Try again in a moment") {
			t.Errorf("%s while busy = (%v, %q), want an error asking to try again", c.tool, isErr, text)
		}
	}

	release()
	for _, c := range calls {
		if isErr, text := callTool(t, s, c.tool, c.args, nil); isErr {
			t.Errorf("%s after: %s", c.tool, text)
		}
	}
}
