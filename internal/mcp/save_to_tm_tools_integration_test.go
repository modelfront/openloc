package mcp_test

import (
	"context"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/testutil"
)

// openloc_save_job_to_tm and openloc_save_file_to_tm write a person-approved
// segment to the project's write TM; an assistant confirm stays out, and a
// linguist, even assigned and with a write token, cannot call them.
func TestIntegrationMCPSaveToTM(t *testing.T) {
	f := newFixture(t)
	tm := seedWriteTM(t, f)
	owner := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	first, _ := firstTranslation(t, owner, f.jobA.ID)
	second := secondTranslation(t, owner, f.jobA.ID)
	testutil.Exec(t, f.pool, `UPDATE translations SET active_text = 'Hallo Welt', status = 'approved', confirmed_via = 'user' WHERE id = $1`, first)
	testutil.Exec(t, f.pool, `UPDATE translations SET active_text = 'Vom Assistenten', status = 'approved', confirmed_via = 'assistant' WHERE id = $1`, second)

	testutil.SeedJobStep(t, f.q, f.projectA.SettingsProfileID, f.jobA.ID, &f.linguistA.ID)
	ling := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.linguistA.ID))
	for name, args := range map[string]map[string]any{
		"openloc_save_job_to_tm":  {"job_id": f.jobA.ID},
		"openloc_save_file_to_tm": {"file_id": f.jobA.FileID},
	} {
		res, err := ling.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
		if err == nil && !res.IsError {
			t.Fatalf("a linguist called %s", name)
		}
	}
	if n := tmEntryCount(t, f, tm.ID); n != 0 {
		t.Fatalf("TM entries after the linguist's calls: %d, want 0", n)
	}

	type summary struct {
		Written   int `json:"written"`
		Unchanged int `json:"unchanged"`
		TMWrites  int `json:"tm_writes"`
		Skipped   struct {
			AutoApproved int `json:"auto_approved"`
		} `json:"skipped"`
	}
	var sum summary
	if isErr, text := callTool(t, owner, "openloc_save_job_to_tm", map[string]any{"job_id": f.jobA.ID}, &sum); isErr {
		t.Fatalf("save job to TM: %s", text)
	}
	if sum.Written != 1 || sum.TMWrites != 1 || sum.Skipped.AutoApproved != 1 {
		t.Fatalf("summary = %+v, want the person's segment written and the assistant's skipped", sum)
	}
	if n := tmEntryCount(t, f, tm.ID); n != 1 {
		t.Fatalf("TM entries = %d, want 1", n)
	}

	// A target language with no job in the file is refused.
	if isErr, _ := callTool(t, owner, "openloc_save_file_to_tm", map[string]any{"file_id": f.jobA.FileID, "target_languages": []string{"fr"}}, nil); !isErr {
		t.Fatal("saved a target language the file has no job in")
	}

	sum = summary{}
	if isErr, text := callTool(t, owner, "openloc_save_file_to_tm", map[string]any{"file_id": f.jobA.FileID, "target_languages": []string{"de"}}, &sum); isErr {
		t.Fatalf("save file to TM: %s", text)
	}
	// The job call already wrote the segment: the file call finds it unchanged.
	if sum.Written != 0 || sum.Unchanged != 1 {
		t.Fatalf("file summary = %+v, want the one segment, unchanged", sum)
	}

	// A file of another tenant does not exist for the caller.
	other := connect(t, f.url, writeToken(t, f, f.tenantB.ID, f.ownerB.ID))
	isErr, text := callTool(t, other, "openloc_save_file_to_tm", map[string]any{"file_id": f.jobA.FileID}, nil)
	if !isErr {
		t.Fatal("another tenant saved the file to TM")
	}
	assertOpaqueNotFound(t, text)
}
