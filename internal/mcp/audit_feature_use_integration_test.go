package mcp_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"openloc/internal/mcp"
	"openloc/internal/testutil"
)

// A successful call of a tool that writes or hands out a file is recorded as
// a use of the MCP for the Store report; a read, and a failed write, are not.
func TestIntegrationMCPAuditMarksFeatureUse(t *testing.T) {
	f := newFixture(t)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	callTool(t, s, "openloc_list_projects", nil, nil)
	if isErr, text := callTool(t, s, "openloc_create_label", map[string]any{"name": "Team"}, nil); isErr {
		t.Fatalf("create_label: %s", text)
	}
	if isErr, text := callTool(t, s, "openloc_export_job", map[string]any{"job_id": f.jobA.ID, "format": "xliff"}, nil); isErr {
		t.Fatalf("export_job: %s", text)
	}
	tm := testutil.SeedTM(t, f.q, f.tenantA.ID, "Memory")
	testutil.SeedTMEntry(t, f.q, tm.ID, "en", "de", "Hello", "Hallo")
	if isErr, text := callTool(t, s, "openloc_export_tmx", map[string]any{"tm_id": tm.ID}, nil); isErr {
		t.Fatalf("export_tmx: %s", text)
	}
	base := testutil.SeedTermBase(t, f.q, f.tenantA.ID, "Terms", "en", "de")
	if isErr, text := callTool(t, s, "openloc_export_terms", map[string]any{"term_base_id": base.ID}, nil); isErr {
		t.Fatalf("export_terms: %s", text)
	}
	var profiles mcp.SegmentationProfileList
	if isErr, text := callTool(t, s, "openloc_list_segmentation_profiles", nil, &profiles); isErr || len(profiles.Profiles) == 0 {
		t.Fatalf("list_segmentation_profiles: %s %+v", text, profiles)
	}
	if isErr, text := callTool(t, s, "openloc_export_segmentation_srx", map[string]any{"profile_id": profiles.Profiles[0].ProfileID}, nil); isErr {
		t.Fatalf("export_segmentation_srx: %s", text)
	}
	if isErr, _ := callTool(t, s, "openloc_create_label", map[string]any{"name": "Team"}, nil); !isErr {
		t.Fatal("a second label of the same name was made, want an error")
	}

	// Reads are recorded in the background.
	testutil.WaitForWithin(t, 3*time.Second, func() bool {
		var n int
		if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM mcp_tool_calls WHERE tenant_id = $1`, f.tenantA.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 8
	}, "the audit rows of the eight calls")
	rows, err := f.pool.Query(context.Background(),
		`SELECT tool, outcome, feature_use FROM mcp_tool_calls WHERE tenant_id = $1 ORDER BY tool, outcome`, f.tenantA.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var tool, outcome string
		var use bool
		if err := rows.Scan(&tool, &outcome, &use); err != nil {
			t.Fatal(err)
		}
		got = append(got, fmt.Sprintf("%s %s %v", tool, outcome, use))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStrings(t, "audit rows", got, []string{
		"openloc_create_label error false", "openloc_create_label ok true",
		"openloc_export_job ok true", "openloc_export_segmentation_srx ok true", "openloc_export_terms ok true",
		"openloc_export_tmx ok true", "openloc_list_projects ok false", "openloc_list_segmentation_profiles ok false",
	})
}
