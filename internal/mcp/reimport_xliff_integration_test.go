package mcp_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"openloc/internal/file"
	"openloc/internal/testutil"
)

func TestIntegrationMCPReimportXLIFF(t *testing.T) {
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
	xliff := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="doc.txt" source-language="en" target-language="de" datatype="plaintext">
    <body>
      <trans-unit id=%q><source>Hello world</source><target>Hallo Welt</target></trans-unit>
    </body>
  </file>
</xliff>`, key)
	upload := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "doc_de.xlf", []byte(xliff))
	target := func() string {
		var text *string
		if err := f.pool.QueryRow(ctx, `
			SELECT t.active_text FROM translations t JOIN segments s ON s.id = t.segment_id
			WHERE s.file_id = $1 AND s.segment_key = $2 AND t.target_language = 'de'`, fid, key).Scan(&text); err != nil {
			t.Fatal(err)
		}
		if text == nil {
			return ""
		}
		return *text
	}
	state := func() (status string, locked bool) {
		if err := f.pool.QueryRow(ctx, `
			SELECT t.status::text, t.locked FROM translations t JOIN segments s ON s.id = t.segment_id
			WHERE s.file_id = $1 AND s.segment_key = $2 AND t.target_language = 'de'`, fid, key).Scan(&status, &locked); err != nil {
			t.Fatal(err)
		}
		return status, locked
	}
	args := map[string]any{"file_id": fid, "target_language": "de", "upload_id": upload}

	var g guardedOut
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", args, &g); isErr {
		t.Fatalf("reimport preview: %s", text)
	}
	if g.Preview == nil || !strings.Contains(g.Preview.Summary, "1 segment changes") {
		t.Fatalf("preview should count the change: %+v", g.Preview)
	}
	// The preview must not promise every change goes back to needs review.
	if !strings.Contains(strings.Join(g.Preview.Effects, " "), "take the status the XLIFF gives them") {
		t.Errorf("preview effects should say the file's status applies: %v", g.Preview.Effects)
	}
	if got := target(); got != "" {
		t.Fatalf("the preview wrote a translation: %q", got)
	}
	var res struct {
		Applied bool `json:"applied"`
		Updated int  `json:"updated"`
	}
	if isErr, text := confirmedCall(t, s, "openloc_reimport_xliff", args, &res); isErr {
		t.Fatalf("reimport confirm: %s", text)
	}
	if !res.Applied || res.Updated != 1 || target() != "Hallo Welt" {
		t.Fatalf("reimport not applied: %+v, target %q", res, target())
	}

	// The same text, final and locked: the status and the lock come from the file.
	signed := strings.Replace(strings.Replace(xliff, "<target>", `<target state="final">`, 1),
		"<trans-unit ", `<trans-unit xmlns:openloc="urn:openloc:xliff" openloc:locked="yes" `, 1)
	signedArgs := map[string]any{"file_id": fid, "target_language": "de",
		"upload_id": stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "doc_de.xlf", []byte(signed))}
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", signedArgs, &g); isErr {
		t.Fatalf("locked preview: %s", text)
	}
	if effects := strings.Join(g.Preview.Effects, " "); !strings.Contains(effects, "1 segment with the same text takes the XLIFF's status") ||
		!strings.Contains(effects, "1 segment is locked") {
		t.Errorf("locked preview should name the status change and the lock: %+v", g.Preview)
	}
	var statusRes struct {
		StatusChanged int `json:"status_changed"`
		Locked        int `json:"locked"`
	}
	if isErr, text := confirmedCall(t, s, "openloc_reimport_xliff", signedArgs, &statusRes); isErr {
		t.Fatalf("locked confirm: %s", text)
	}
	status, locked := state()
	if statusRes.StatusChanged != 1 || statusRes.Locked != 1 || status != "approved" || !locked {
		t.Errorf("locked import: %+v, status %s locked %v; want one status change, approved and locked", statusRes, status, locked)
	}

	// A file that unlocks the locked segment waits, and the preview says what
	// waits and how to go on: force=true to unlock, keep_locks=true to keep
	// the lock and apply the rest.
	reimportArgs := func(target string) map[string]any {
		x := strings.Replace(xliff, "<target>Hallo Welt</target>", `<target state="translated">`+target+`</target>`, 1)
		return map[string]any{"file_id": fid, "target_language": "de",
			"upload_id": stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "doc_de.xlf", []byte(x))}
	}
	summary := func(args map[string]any) string {
		t.Helper()
		var g guardedOut
		if isErr, text := callTool(t, s, "openloc_reimport_xliff", args, &g); isErr || g.Preview == nil {
			t.Fatalf("preview: %s", text)
		}
		return g.Preview.Summary
	}
	unlockArgs := reimportArgs("Hallo Welt")
	editArgs := reimportArgs("Hallo, Welt")
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"unlock", unlockArgs, "the XLIFF unlocks 1 locked segment. Call again with force=true to apply it, or with keep_locks=true to apply the rest and keep those segments locked."},
		{"unlock and new text", editArgs, "the XLIFF changes 1 approved segment and unlocks 1 locked segment. Call again with force=true to apply it; add keep_locks=true to keep the locked segments locked."},
	} {
		if got := summary(tc.args); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%s: unforced preview summary %q, want it to end %q", tc.name, got, tc.want)
		}
	}
	var waiting struct {
		Applied           bool     `json:"applied"`
		ForceRequired     bool     `json:"force_required"`
		SkippedUnlock     int      `json:"skipped_unlock"`
		SkippedUnlockKeys []string `json:"skipped_unlock_keys"`
	}
	if isErr, text := confirmedCall(t, s, "openloc_reimport_xliff", unlockArgs, &waiting); isErr {
		t.Fatalf("unforced unlocking confirm: %s", text)
	}
	if status, locked := state(); waiting.Applied || !waiting.ForceRequired || waiting.SkippedUnlock != 1 ||
		!slices.Equal(waiting.SkippedUnlockKeys, []string{key}) || !locked || status != "approved" {
		t.Errorf("unforced unlocking import: %+v, status %s locked %v; want nothing applied, the key waiting to be unlocked", waiting, status, locked)
	}

	keepArgs := maps.Clone(unlockArgs)
	keepArgs["keep_locks"] = true
	var kept struct {
		Applied       bool `json:"applied"`
		SkippedLocked int  `json:"skipped_locked"`
		Unlocked      int  `json:"unlocked"`
	}
	if isErr, text := confirmedCall(t, s, "openloc_reimport_xliff", keepArgs, &kept); isErr {
		t.Fatalf("keep_locks confirm: %s", text)
	}
	if status, locked := state(); !kept.Applied || kept.SkippedLocked != 1 || kept.Unlocked != 0 || !locked || status != "approved" {
		t.Errorf("keep_locks import: %+v, status %s locked %v; want it applied with the segment skipped and still locked", kept, status, locked)
	}

	forceArgs := maps.Clone(unlockArgs)
	forceArgs["force"] = true
	var g2 guardedOut
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", forceArgs, &g2); isErr {
		t.Fatalf("unlocking preview: %s", text)
	}
	if effects := strings.Join(g2.Preview.Effects, " "); !strings.Contains(effects, "1 locked segment is unlocked") ||
		!strings.HasSuffix(g2.Preview.Summary, ": 1 segment changes.") {
		t.Errorf("unlocking preview should count the change and name the unlock: %+v", g2.Preview)
	}
	var unlockRes struct {
		Unlocked int `json:"unlocked"`
	}
	if isErr, text := confirmedCall(t, s, "openloc_reimport_xliff", forceArgs, &unlockRes); isErr {
		t.Fatalf("unlocking confirm: %s", text)
	}
	if status, locked := state(); unlockRes.Unlocked != 1 || status != "approved" || locked {
		t.Errorf("unlocking import: %+v, status %s locked %v; want one unlock, approved and unlocked", unlockRes, status, locked)
	}

	// Unlocked now, the new text only overwrites an approved segment. A caller
	// that asked to keep locks is told to ask again. The endpoint rate-limits
	// per token (burst 20), so this phase starts a new session.
	s = connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	editKeepArgs := maps.Clone(editArgs)
	editKeepArgs["keep_locks"] = true
	for _, tc := range []struct {
		name string
		args map[string]any
		want string
	}{
		{"overwrite", editArgs, "the XLIFF changes 1 approved segment. Call again with force=true to apply it."},
		{"overwrite, keep locks", editKeepArgs, "the XLIFF changes 1 approved segment. Call again with force=true and keep_locks=true to apply it."},
	} {
		if got := summary(tc.args); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%s: unforced preview summary %q, want it to end %q", tc.name, got, tc.want)
		}
	}
	editForceArgs := maps.Clone(editArgs)
	editForceArgs["force"] = true
	var g3 guardedOut
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", editForceArgs, &g3); isErr {
		t.Fatalf("overwrite preview: %s", text)
	}
	if effects := strings.Join(g3.Preview.Effects, " "); !strings.Contains(effects, "1 approved segment is overwritten.") {
		t.Errorf("forced overwrite preview should count the approved segment it overwrites: %+v", g3.Preview)
	}
	var overwriteRes struct {
		ApprovedOverwritten int `json:"approved_overwritten"`
	}
	if isErr, text := confirmedCall(t, s, "openloc_reimport_xliff", editForceArgs, &overwriteRes); isErr {
		t.Fatalf("overwrite confirm: %s", text)
	}
	if overwriteRes.ApprovedOverwritten != 1 || target() != "Hallo, Welt" {
		t.Errorf("forced overwrite: %+v, target %q; want 1 approved overwritten and the new text", overwriteRes, target())
	}

	// Wrong language, a project manager, an unassigned linguist, another tenant.
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", map[string]any{"file_id": fid, "target_language": "fr", "upload_id": upload}, nil); !isErr || !strings.Contains(text, "not in the project") {
		t.Errorf("a language outside the project previewed: %v %s", isErr, text)
	}
	pm := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "pm@test.com", "pass", "project_manager")
	pmUpload := stageUpload(t, f, store, f.tenantA.ID, pm.ID, "doc_de.xlf", []byte(xliff))
	if isErr, text := callTool(t, connect(t, f.url, writeToken(t, f, f.tenantA.ID, pm.ID)), "openloc_reimport_xliff",
		map[string]any{"file_id": fid, "target_language": "de", "upload_id": pmUpload}, nil); isErr {
		t.Errorf("a project manager could not preview an import: %s", text)
	}
	lingUpload := stageUpload(t, f, store, f.tenantA.ID, f.linguistA.ID, "doc_de.xlf", []byte(xliff))
	if isErr, text := callTool(t, connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.linguistA.ID)), "openloc_reimport_xliff",
		map[string]any{"file_id": fid, "target_language": "de", "upload_id": lingUpload}, nil); !isErr || !strings.Contains(text, "not assigned") {
		t.Errorf("a linguist previewed an import into a task not assigned to them: %v %s", isErr, text)
	}
	fileB := seedJobWithSegments(t, f.q, f.projectB.ID, "b.txt", "fr", []string{"x"}).FileID
	if isErr, text := callTool(t, s, "openloc_reimport_xliff", map[string]any{"file_id": fileB, "target_language": "fr", "upload_id": upload}, nil); !isErr {
		t.Error("previewed a re-import into tenant B's file")
	} else {
		assertOpaqueNotFound(t, text)
	}
}
