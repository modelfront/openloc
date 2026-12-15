package job_test

import (
	"net/http"
	"testing"

	"openloc/internal/testutil"
)

// The file action takes an optional list of target languages: only those
// languages reach the TM; omitted means every language of the file.

func (f saveToTMFixture) countLang(t *testing.T, lang string) int64 {
	t.Helper()
	return testutil.CountRows(t, f.pool,
		`SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND target_language = $2`, f.tmID, lang)
}

func TestIntegrationSaveToTM_File_OnlyChosenLanguages(t *testing.T) {
	f := newSaveToTMFixture(t, "de", "fr")
	f.seedEveryKind(t, "de", "fr")

	code, sum := f.post(t, f.filePath(), map[string]any{"target_languages": []string{"DE"}}, f.manager, "project_manager")
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if sum.Written != 2 {
		t.Errorf("summary = %+v, want written 2 (de only)", sum)
	}
	if n := f.countLang(t, "de"); n != 2 {
		t.Errorf("de entries = %d, want 2", n)
	}
	if n := f.countLang(t, "fr"); n != 0 {
		t.Errorf("fr entries = %d, want 0", n)
	}
}

// A language with no job in the file is refused, and nothing is written, not
// even for the valid languages next to it.
func TestIntegrationSaveToTM_File_UnknownLanguageRefused(t *testing.T) {
	f := newSaveToTMFixture(t, "de", "fr")
	f.seedEveryKind(t, "de", "fr")

	code, _ := f.post(t, f.filePath(), map[string]any{"target_languages": []string{"de", "it"}}, f.manager, "project_manager")
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
	assertSources(t, f.tmSources(t))
}

// An empty list is not "every language": it is refused like any list that
// names nothing to save.
func TestIntegrationSaveToTM_File_EmptyListRefused(t *testing.T) {
	f := newSaveToTMFixture(t, "de", "fr")
	f.seedEveryKind(t, "de", "fr")

	code, _ := f.post(t, f.filePath(), map[string]any{"target_languages": []string{}}, f.manager, "project_manager")
	if code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
	assertSources(t, f.tmSources(t))
}
