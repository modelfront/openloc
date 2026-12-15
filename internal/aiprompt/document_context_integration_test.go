package aiprompt_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A prompt's document context and TM-match count round-trip through create
// and edit, fall back to the defaults when a client leaves them out, and are
// range-checked by the server, not only by the form.
func TestIntegrationAIPromptDocumentContext(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TenantDoc")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "ownerDoc@test.com", "pass", "owner")
	ctx := context.Background()

	post := func(body map[string]any) (int, int64) {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/ai/prompts", body, owner.ID, tenant.ID, "owner")
		var resp struct {
			Data struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		if rec.Code == http.StatusCreated {
			testutil.DecodeJSON(t, rec, &resp)
		}
		return rec.Code, resp.Data.ID
	}
	stored := func(id int64) db.AiPrompt {
		t.Helper()
		p, err := q.GetAIPrompt(ctx, db.GetAIPromptParams{ID: id, TenantID: tenant.ID})
		if err != nil {
			t.Fatalf("get prompt: %v", err)
		}
		return p
	}

	// A client that predates the settings gets today's behaviour.
	code, plainID := post(map[string]any{"name": "Plain", "prompt_text": "Translate.", "out_text": true})
	if code != http.StatusCreated {
		t.Fatalf("create without settings: %d", code)
	}
	if p := stored(plainID); p.DocumentContext != "none" || p.NeighborCount != 2 || p.TmMatchLimit != 1 {
		t.Errorf("defaults = %q/%d/%d, want none/2/1", p.DocumentContext, p.NeighborCount, p.TmMatchLimit)
	}

	code, id := post(map[string]any{
		"name": "With context", "prompt_text": "Translate.", "out_text": true,
		"document_context": "neighbors", "neighbor_count": 4, "tm_match_limit": 3,
	})
	if code != http.StatusCreated {
		t.Fatalf("create with settings: %d", code)
	}
	if p := stored(id); p.DocumentContext != "neighbors" || p.NeighborCount != 4 || p.TmMatchLimit != 3 {
		t.Errorf("stored = %q/%d/%d, want neighbors/4/3", p.DocumentContext, p.NeighborCount, p.TmMatchLimit)
	}

	// The top of the range is stored as sent.
	code, wideID := post(map[string]any{
		"name": "Wide context", "prompt_text": "Translate.", "out_text": true,
		"document_context": "neighbors", "neighbor_count": 10,
	})
	if code != http.StatusCreated {
		t.Fatalf("create with 10 nearby segments: %d", code)
	}
	if p := stored(wideID); p.NeighborCount != 10 {
		t.Errorf("stored neighbor_count = %d, want 10", p.NeighborCount)
	}

	rec := testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/prompts/%d", id), map[string]any{
		"name": "With context", "prompt_text": "Translate.", "out_text": true,
		"document_context": "file", "neighbor_count": 4, "tm_match_limit": 5,
	}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if p := stored(id); p.DocumentContext != "file" || p.TmMatchLimit != 5 {
		t.Errorf("after edit = %q/%d, want file/5", p.DocumentContext, p.TmMatchLimit)
	}

	for name, bad := range map[string]map[string]any{
		"unknown mode":      {"document_context": "everything"},
		"too many":          {"neighbor_count": 11},
		"too many TM":       {"tm_match_limit": 6},
		"negative TM limit": {"tm_match_limit": -1},
	} {
		body := map[string]any{"name": "Bad " + name, "prompt_text": "x", "out_text": true}
		for k, v := range bad {
			body[k] = v
		}
		if code, _ := post(body); code != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400", name, code)
		}
		rec := testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/prompts/%d", id), body, owner.ID, tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	if p := stored(id); p.DocumentContext != "file" || p.TmMatchLimit != 5 {
		t.Errorf("a rejected edit changed the prompt: %q/%d", p.DocumentContext, p.TmMatchLimit)
	}
}

// The preview shows what a document context sends and the batch limits of the
// engine row it is shown on.
func TestIntegrationAIPromptPreview_DocumentAndBatchLimits(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TenantPrev")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "ownerPrev@test.com", "pass", "owner")

	type preview struct {
		Data struct {
			Appended        string `json:"appended"`
			Instruction     string `json:"instruction"`
			DocumentPreview string `json:"document_preview"`
			BatchSegments   int    `json:"batch_segments"`
			BatchChars      int    `json:"batch_chars"`
		} `json:"data"`
	}
	get := func(body map[string]any) preview {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/ai/prompts/preview", body, owner.ID, tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var p preview
		testutil.DecodeJSON(t, rec, &p)
		return p
	}

	plain := get(map[string]any{"prompt_text": "For <project_name>.", "out_text": true})
	if plain.Data.DocumentPreview != "" || strings.Contains(plain.Data.Appended, "document_context") {
		t.Errorf("no document context asked for, but the preview shows one: %+v", plain.Data)
	}
	if plain.Data.BatchSegments != 10 || plain.Data.BatchChars != 12000 {
		t.Errorf("default limits %d/%d, want 10/12000", plain.Data.BatchSegments, plain.Data.BatchChars)
	}
	// The project token keeps its marker: a prompt has no one project.
	if !strings.Contains(plain.Data.Instruction, "<project_name>") {
		t.Errorf("instruction lost its token: %q", plain.Data.Instruction)
	}

	withDoc := get(map[string]any{
		"prompt_text": "x", "out_text": true, "document_context": "file",
		"settings": map[string]any{"batch_segments": 5, "batch_chars": 20000},
	})
	if !strings.Contains(withDoc.Data.DocumentPreview, `"document_context"`) || !strings.Contains(withDoc.Data.Appended, "document_context") {
		t.Errorf("file context not previewed: %+v", withDoc.Data)
	}
	if withDoc.Data.BatchSegments != 5 || withDoc.Data.BatchChars != 20000 {
		t.Errorf("row limits %d/%d, want 5/20000", withDoc.Data.BatchSegments, withDoc.Data.BatchChars)
	}
}
