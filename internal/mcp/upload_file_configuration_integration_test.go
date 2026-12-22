package mcp_test

// A project names no file configuration per format through the tools: each
// upload tool takes filter_profile_id, the configuration that file is read
// with. The stored file names it; a configuration of another format is
// refused.

import (
	"context"
	"testing"

	"openloc/internal/file"
	"openloc/internal/filterprofile"
	"openloc/internal/testutil"
)

func TestIntegrationMCPUploadPicksFileConfiguration(t *testing.T) {
	store := file.NewMemoryStore()
	f := newFixtureWithStore(t, store)
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	plainTXT := testutil.BuiltinFilterProfile(t, f.q, "builtin:txt-plain@1")
	plainJSON := testutil.BuiltinFilterProfile(t, f.q, "builtin:json_i18n-plain@1")
	readWith := func(t *testing.T, name string) string {
		t.Helper()
		files, err := f.q.ListFilesByProject(context.Background(), f.projectA.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, pf := range files {
			if pf.Name == name {
				if n := filterprofile.SnapshotName(pf.FilterProfile); n != nil {
					return *n
				}
				return ""
			}
		}
		t.Fatalf("no file %s in the project", name)
		return ""
	}

	t.Run("upload_text_file", func(t *testing.T) {
		if isErr, text := callTool(t, s, "openloc_upload_text_file", map[string]any{
			"project_id": f.projectA.ID, "filename": "picked.txt", "content": "Hello <b>there</b>\n", "filter_profile_id": plainTXT,
		}, nil); isErr {
			t.Fatalf("upload_text_file: %s", text)
		}
		if got := readWith(t, "picked.txt"); got != "Plain text strings" {
			t.Errorf("picked.txt read with %q, want Plain text strings", got)
		}
		if isErr, _ := callTool(t, s, "openloc_upload_text_file", map[string]any{
			"project_id": f.projectA.ID, "filename": "wrong.txt", "content": "Hi\n", "filter_profile_id": plainJSON,
		}, nil); !isErr {
			t.Error("a JSON configuration for a .txt file was accepted")
		}
	})

	t.Run("attach_uploaded_file", func(t *testing.T) {
		up := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "one-attached.txt", []byte("One\n"))
		if isErr, text := callTool(t, s, "openloc_attach_uploaded_file", map[string]any{
			"project_id": f.projectA.ID, "upload_id": up, "filter_profile_id": plainTXT,
		}, nil); isErr {
			t.Fatalf("attach_uploaded_file: %s", text)
		}
		if got := readWith(t, "one-attached.txt"); got != "Plain text strings" {
			t.Errorf("one-attached.txt read with %q, want Plain text strings", got)
		}
	})

	t.Run("attach_uploaded_files", func(t *testing.T) {
		picked := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "batch-picked.txt", []byte("Two\n"))
		left := stageUpload(t, f, store, f.tenantA.ID, f.ownerA.ID, "batch-left.txt", []byte("Three\n"))
		var out attachedFilesOut
		if isErr, text := callTool(t, s, "openloc_attach_uploaded_files", map[string]any{
			"project_id": f.projectA.ID,
			"files":      []map[string]any{{"upload_id": picked, "filter_profile_id": plainTXT}, {"upload_id": left}},
		}, &out); isErr || out.Added != 2 {
			t.Fatalf("attach_uploaded_files: %v %s %+v", isErr, text, out)
		}
		if got := readWith(t, "batch-picked.txt"); got != "Plain text strings" {
			t.Errorf("batch-picked.txt read with %q, want Plain text strings", got)
		}
		if got := readWith(t, "batch-left.txt"); got == "Plain text strings" {
			t.Errorf("batch-left.txt read with %q, want the project's", got)
		}
	})
}
