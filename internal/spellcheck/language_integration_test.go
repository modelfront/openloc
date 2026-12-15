package spellcheck_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"openloc/internal/testutil"
)

// ltLanguages is the language list of LanguageTool 6.8 (GET /v2/languages,
// longCode only). Spanish has no US rules; Turkish has no rules at all.
var ltLanguages = []string{
	"ar", "ast-ES", "be-BY", "br-FR", "ca-ES", "ca-ES-balear", "ca-ES-valencia", "crh-UA", "da-DK",
	"de", "de-AT", "de-CH", "de-DE", "de-LU", "el-GR", "en", "en-AU", "en-CA", "en-GB", "en-NZ",
	"en-US", "en-ZA", "eo", "es", "es-AR", "es-ES", "fa", "fa-IR", "fr", "fr-BE", "fr-CA", "fr-CH",
	"fr-FR", "ga-IE", "gl-ES", "it", "it-IT", "ja-JP", "km-KH", "nl", "nl-BE", "nl-NL", "pl-PL", "pt",
	"pt-AO", "pt-BR", "pt-MZ", "pt-PT", "ro-RO", "ru-RU", "sk-SK", "sl-SI", "sv", "sv-SE", "ta-IN",
	"tl-PH", "uk-UA", "zh-CN",
}

// realisticLT answers like a real LanguageTool: GET …/languages lists
// ltLanguages, and a check in a language outside that list is a 400 with
// LanguageTool's own message. A known language flags `flag`. It records the
// language of every check it received.
type realisticLT struct {
	*httptest.Server
	mu            sync.Mutex
	checked       []string
	listAvailable bool
}

func newRealisticLT(t *testing.T, flag string, listAvailable bool) *realisticLT {
	t.Helper()
	lt := &realisticLT{listAvailable: listAvailable}
	known := map[string]bool{}
	for _, code := range ltLanguages {
		known[code] = true
	}
	lt.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/languages":
			if !lt.listAvailable {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			list := make([]map[string]string, 0, len(ltLanguages))
			for _, code := range ltLanguages {
				list = append(list, map[string]string{"name": code, "code": strings.SplitN(code, "-", 2)[0], "longCode": code})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(list)
		case "/v2/check":
			if err := r.ParseForm(); err != nil {
				http.Error(w, "bad form", http.StatusBadRequest)
				return
			}
			lang := r.Form.Get("language")
			lt.mu.Lock()
			lt.checked = append(lt.checked, lang)
			lt.mu.Unlock()
			if !known[lang] {
				http.Error(w, fmt.Sprintf("Error: '%s' is not a language code known to LanguageTool. Supported language codes are: %s.",
					lang, strings.Join(ltLanguages, ", ")), http.StatusBadRequest)
				return
			}
			text := r.Form.Get("text")
			matches := []map[string]any{}
			if idx := utf16Index(text, flag); idx >= 0 {
				matches = append(matches, map[string]any{
					"message": "Possible spelling mistake found.", "offset": idx, "length": utf16Len(flag),
					"replacements": []map[string]string{{"value": "mundo"}},
					"rule":         map[string]any{"id": "MORFOLOGIK_RULE_ES", "category": map[string]string{"id": "TYPOS"}},
				})
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"matches": matches})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(lt.Close)
	return lt
}

func (lt *realisticLT) checkURL() string { return lt.URL + "/v2/check" }

func (lt *realisticLT) checkedLanguages() []string {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	return append([]string(nil), lt.checked...)
}

type checkedLanguage struct {
	Requested string `json:"requested"`
	Used      string `json:"used"`
	Status    string `json:"status"`
}

type liveLanguageResponse struct {
	Matches  []json.RawMessage `json:"matches"`
	Language checkedLanguage   `json:"language"`
}

type jobLanguageResponse struct {
	Data struct {
		Results  []json.RawMessage `json:"results"`
		Failed   int               `json:"failed"`
		Language checkedLanguage   `json:"language"`
	} `json:"data"`
}

func liveCheck(t *testing.T, s scenario, text, language string) liveLanguageResponse {
	t.Helper()
	rec := testutil.DoRequest(t, s.router, http.MethodPost, "/api/spellcheck",
		map[string]any{"text": text, "language": language, "job_id": s.jobID}, s.userID, s.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("live spellcheck in %s: want 200, got %d: %s", language, rec.Code, rec.Body.String())
	}
	var resp liveLanguageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	return resp
}

func jobCheck(t *testing.T, s scenario) jobLanguageResponse {
	t.Helper()
	rec := testutil.DoRequest(t, s.router, http.MethodPost, fmt.Sprintf("/api/jobs/%d/spellcheck", s.jobID),
		map[string]any{"translation_ids": []int64{s.translation.ID}}, s.userID, s.tenantID)
	if rec.Code != http.StatusOK {
		t.Fatalf("job spellcheck: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp jobLanguageResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	return resp
}

func assertLanguage(t *testing.T, got checkedLanguage, want checkedLanguage) {
	t.Helper()
	if got != want {
		t.Errorf("language = %+v, want %+v", got, want)
	}
}

// LanguageTool has Spanish rules but none for Spanish (US). A job into es-US
// is checked with plain Spanish, and the answer says so.
func TestIntegrationSpellcheckLive_LocaleWithoutRulesUsesPlainLanguage(t *testing.T) {
	lt := newRealisticLT(t, "mundoo", true)
	s := setupScenarioLang(t, lt.checkURL(), "Hola mundoo.", "es-us")

	resp := liveCheck(t, s, "Hola mundoo.", "es-US")

	if len(resp.Matches) != 1 {
		t.Errorf("want the typo flagged by the Spanish rules, got %d matches", len(resp.Matches))
	}
	assertLanguage(t, resp.Language, checkedLanguage{Requested: "es-us", Used: "es", Status: "fallback"})
	if got := lt.checkedLanguages(); len(got) != 1 || got[0] != "es" {
		t.Errorf("LanguageTool got checks in %v, want exactly one in \"es\"", got)
	}
}

func TestIntegrationSpellcheckJob_LocaleWithoutRulesUsesPlainLanguage(t *testing.T) {
	lt := newRealisticLT(t, "mundoo", true)
	s := setupScenarioLang(t, lt.checkURL(), "Hola mundoo.", "es-us")

	resp := jobCheck(t, s)

	if resp.Data.Failed != 0 || len(resp.Data.Results) != 1 {
		t.Errorf("want 1 result and 0 failed, got %d results and %d failed", len(resp.Data.Results), resp.Data.Failed)
	}
	assertLanguage(t, resp.Data.Language, checkedLanguage{Requested: "es-us", Used: "es", Status: "fallback"})
}

// A locale LanguageTool has its own rules for keeps them.
func TestIntegrationSpellcheckLive_LocaleWithRulesIsExact(t *testing.T) {
	lt := newRealisticLT(t, "mundoo", true)
	s := setupScenarioLang(t, lt.checkURL(), "Hola mundoo.", "es-ar")

	resp := liveCheck(t, s, "Hola mundoo.", "es-ar")

	assertLanguage(t, resp.Language, checkedLanguage{Requested: "es-ar", Used: "es-ar", Status: "exact"})
	if got := lt.checkedLanguages(); len(got) != 1 || got[0] != "es-AR" {
		t.Errorf("LanguageTool got checks in %v, want exactly one in \"es-AR\"", got)
	}
}

// A language LanguageTool has nothing for is a clear "not supported", never a
// server error, and LanguageTool is not asked.
func TestIntegrationSpellcheckLive_LanguageWithoutRulesIsUnsupported(t *testing.T) {
	lt := newRealisticLT(t, "merhabaa", true)
	s := setupScenarioLang(t, lt.checkURL(), "Merhabaa dünya.", "tr")

	resp := liveCheck(t, s, "Merhabaa dünya.", "tr")

	if len(resp.Matches) != 0 {
		t.Errorf("want no matches, got %d", len(resp.Matches))
	}
	assertLanguage(t, resp.Language, checkedLanguage{Requested: "tr", Used: "", Status: "unsupported"})
	if got := lt.checkedLanguages(); len(got) != 0 {
		t.Errorf("LanguageTool was asked to check in %v", got)
	}
}

func TestIntegrationSpellcheckJob_LanguageWithoutRulesIsUnsupported(t *testing.T) {
	lt := newRealisticLT(t, "merhabaa", true)
	s := setupScenarioLang(t, lt.checkURL(), "Merhabaa dünya.", "tr")

	resp := jobCheck(t, s)

	if resp.Data.Failed != 0 || len(resp.Data.Results) != 0 {
		t.Errorf("want 0 results and 0 failed, got %d results and %d failed", len(resp.Data.Results), resp.Data.Failed)
	}
	assertLanguage(t, resp.Data.Language, checkedLanguage{Requested: "tr", Used: "", Status: "unsupported"})
}

// Without LanguageTool's list the old mapping is tried first; when
// LanguageTool refuses the locale, the plain language is checked instead.
func TestIntegrationSpellcheckLive_LocaleWithoutRulesFallsBackWithoutList(t *testing.T) {
	lt := newRealisticLT(t, "mundoo", false)
	s := setupScenarioLang(t, lt.checkURL(), "Hola mundoo.", "es-us")

	resp := liveCheck(t, s, "Hola mundoo.", "es-US")

	if len(resp.Matches) != 1 {
		t.Errorf("want the typo flagged by the Spanish rules, got %d matches", len(resp.Matches))
	}
	assertLanguage(t, resp.Language, checkedLanguage{Requested: "es-us", Used: "es", Status: "fallback"})
	if got := lt.checkedLanguages(); len(got) != 2 || got[0] != "es-US" || got[1] != "es" {
		t.Errorf("LanguageTool got checks in %v, want es-US, then es", got)
	}
}

func TestIntegrationSpellcheckJob_LocaleWithoutRulesFallsBackWithoutList(t *testing.T) {
	lt := newRealisticLT(t, "mundoo", false)
	s := setupScenarioLang(t, lt.checkURL(), "Hola mundoo.", "es-us")

	resp := jobCheck(t, s)

	if resp.Data.Failed != 0 || len(resp.Data.Results) != 1 {
		t.Errorf("want 1 result and 0 failed, got %d results and %d failed", len(resp.Data.Results), resp.Data.Failed)
	}
	assertLanguage(t, resp.Data.Language, checkedLanguage{Requested: "es-us", Used: "es", Status: "fallback"})
}

// Without the list, LanguageTool's 400 for a language it has nothing for is
// still "not supported", not a 5xx and not a failed check.
func TestIntegrationSpellcheckLive_LanguageWithoutRulesIsUnsupportedWithoutList(t *testing.T) {
	lt := newRealisticLT(t, "merhabaa", false)
	s := setupScenarioLang(t, lt.checkURL(), "Merhabaa dünya.", "tr")

	resp := liveCheck(t, s, "Merhabaa dünya.", "tr")

	assertLanguage(t, resp.Language, checkedLanguage{Requested: "tr", Used: "", Status: "unsupported"})
}

func TestIntegrationSpellcheckJob_LanguageWithoutRulesIsUnsupportedWithoutList(t *testing.T) {
	lt := newRealisticLT(t, "merhabaa", false)
	s := setupScenarioLang(t, lt.checkURL(), "Merhabaa dünya.", "tr")

	resp := jobCheck(t, s)

	if resp.Data.Failed != 0 {
		t.Errorf("failed = %d, want 0: an unknown language is not a failed check", resp.Data.Failed)
	}
	assertLanguage(t, resp.Data.Language, checkedLanguage{Requested: "tr", Used: "", Status: "unsupported"})
}

// A LanguageTool that is down stays a server error on the live check, so it
// is still counted and logged.
func TestIntegrationSpellcheckLive_OutageStaysAnError(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	t.Cleanup(down.Close)
	s := setupScenarioLang(t, down.URL+"/v2/check", "Hola mundoo.", "es-us")

	rec := testutil.DoRequest(t, s.router, http.MethodPost, "/api/spellcheck",
		map[string]any{"text": "Hola mundoo.", "language": "es"}, s.userID, s.tenantID)
	if rec.Code != http.StatusBadGateway {
		t.Errorf("LanguageTool down: want 502, got %d: %s", rec.Code, rec.Body.String())
	}
}
