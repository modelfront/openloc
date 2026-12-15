package spellcheck

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
)

// lt68 is the longCode list of LanguageTool 6.8 (GET /v2/languages).
var lt68 = []string{
	"ar", "ast-ES", "be-BY", "br-FR", "ca-ES", "ca-ES-balear", "ca-ES-valencia", "crh-UA", "da-DK",
	"de", "de-AT", "de-CH", "de-DE", "de-LU", "el-GR", "en", "en-AU", "en-CA", "en-GB", "en-NZ",
	"en-US", "en-ZA", "eo", "es", "es-AR", "es-ES", "fa", "fa-IR", "fr", "fr-BE", "fr-CA", "fr-CH",
	"fr-FR", "ga-IE", "gl-ES", "it", "it-IT", "ja-JP", "km-KH", "nl", "nl-BE", "nl-NL", "pl-PL", "pt",
	"pt-AO", "pt-BR", "pt-MZ", "pt-PT", "ro-RO", "ru-RU", "sk-SK", "sl-SI", "sv", "sv-SE", "ta-IN",
	"tl-PH", "uk-UA", "zh-CN",
}

func knownSet(codes []string) map[string]bool {
	set := make(map[string]bool, len(codes))
	for _, c := range codes {
		set[c] = true
	}
	return set
}

func TestResolveLanguage(t *testing.T) {
	known := knownSet(lt68)
	tests := []struct {
		in         string
		wantLT     string
		wantUsed   string
		wantStatus LanguageStatus
	}{
		// A locale without its own rules falls back to the plain language.
		{"es-us", "es", "es", LanguageFallback},
		{"es-US", "es", "es", LanguageFallback},
		{"es-419", "es", "es", LanguageFallback},
		{"sv-fi", "sv", "sv", LanguageFallback},
		// …through the default variant where the bare code spell-checks nothing.
		{"de-li", "de-DE", "de-de", LanguageFallback},
		{"en-in", "en-US", "en-us", LanguageFallback},
		{"pt-cv", "pt-PT", "pt-pt", LanguageFallback},
		{"ca-ad", "ca-ES", "ca-es", LanguageFallback},

		// Locales LanguageTool has, and bare codes, are exact.
		{"es", "es", "es", LanguageExact},
		{"es-ar", "es-AR", "es-ar", LanguageExact},
		{"pt-br", "pt-BR", "pt-br", LanguageExact},
		{"fr-ca", "fr-CA", "fr-ca", LanguageExact},
		{"de", "de-DE", "de-de", LanguageExact},
		{"pl", "pl-PL", "pl-pl", LanguageExact},

		// LanguageTool has no script codes, so a script is never checked as asked.
		{"zh-hans", "zh-CN", "zh-cn", LanguageFallback},
		{"zh-hant", "zh-CN", "zh-cn", LanguageFallback},

		// Nothing for the language at all.
		{"tr", "", "", LanguageUnsupported},
		{"tr-tr", "", "", LanguageUnsupported},
		{"", "", "", LanguageUnsupported},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got := resolveLanguage(tt.in, known)
			if got.lt != tt.wantLT || got.Used != tt.wantUsed || got.Status != tt.wantStatus {
				t.Errorf("resolveLanguage(%q) = lt %q, used %q, %s; want lt %q, used %q, %s",
					tt.in, got.lt, got.Used, got.Status, tt.wantLT, tt.wantUsed, tt.wantStatus)
			}
		})
	}
}

// Without LanguageTool's list the mapping alone decides; LanguageTool's 400
// settles a code it does not know (see Client.Check).
func TestResolveLanguageWithoutList(t *testing.T) {
	got := resolveLanguage("es-us", nil)
	if got.lt != "es-US" || got.Status != LanguageExact {
		t.Errorf("without the list: lt %q, %s; want the mapping's es-US", got.lt, got.Status)
	}
	if got := resolveLanguage("zh-hant", nil); got.lt != "zh-CN" || got.Status != LanguageFallback {
		t.Errorf("zh-hant without the list: lt %q, %s; want zh-CN as a fallback", got.lt, got.Status)
	}
}

// When LanguageTool refuses a code, the plain language is next; refusing the
// plain language leaves nothing.
func TestRefusedLanguage(t *testing.T) {
	tests := []struct {
		in         Language
		wantLT     string
		wantStatus LanguageStatus
	}{
		{resolveLanguage("es-us", nil), "es", LanguageFallback},
		{resolveLanguage("de-li", nil), "de-DE", LanguageFallback},
		{resolveLanguage("es", nil), "", LanguageUnsupported},
		{resolveLanguage("tr", nil), "", LanguageUnsupported},
		{refusedLanguage(resolveLanguage("es-us", nil)), "", LanguageUnsupported},
	}
	for _, tt := range tests {
		got := refusedLanguage(tt.in)
		if got.lt != tt.wantLT || got.Status != tt.wantStatus || got.Requested != tt.in.Requested {
			t.Errorf("refusedLanguage(%+v) = %+v; want lt %q, %s", tt.in, got, tt.wantLT, tt.wantStatus)
		}
	}
}

func TestLanguagesURL(t *testing.T) {
	tests := map[string]string{
		"http://localhost:9008/v2/check":        "http://localhost:9008/v2/languages",
		"http://languagetool:8010/v2/check/":    "http://languagetool:8010/v2/languages",
		"https://api.languagetool.org/v2/check": "https://api.languagetool.org/v2/languages",
		"http://127.0.0.1:1234":                 "",
		"http://127.0.0.1:1234/v2/something":    "",
	}
	for in, want := range tests {
		if got := languagesURL(in); got != want {
			t.Errorf("languagesURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// languagesServer serves lt68 at /v2/languages, or fails while `down` is set,
// and counts the requests.
func languagesServer(t *testing.T) (srv *httptest.Server, requests *atomic.Int32, down *atomic.Bool) {
	t.Helper()
	requests, down = new(atomic.Int32), new(atomic.Bool)
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if down.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		list := make([]map[string]string, len(lt68))
		for i, c := range lt68 {
			list[i] = map[string]string{"longCode": c}
		}
		_ = json.NewEncoder(w).Encode(list)
	}))
	t.Cleanup(srv.Close)
	return srv, requests, down
}

// The list is fetched once and served from memory until it is due again; a
// failed refresh keeps the list it had.
func TestLanguageListCachesAndKeepsStaleOnFailure(t *testing.T) {
	srv, requests, down := languagesServer(t)
	list := newLanguageList(srv.URL+"/v2/check", srv.Client())
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if codes := list.get(ctx); !codes["es-AR"] || codes["es-US"] {
			t.Fatalf("get #%d: es-AR %v, es-US %v; want LanguageTool's list", i, codes["es-AR"], codes["es-US"])
		}
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("3 gets made %d requests, want 1", got)
	}

	down.Store(true)
	list.mu.Lock()
	list.next = time.Time{}
	list.mu.Unlock()
	if codes := list.get(ctx); !codes["es-AR"] {
		t.Error("a failed refresh dropped the list it had")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("refresh made %d requests in all, want 2", got)
	}
	// The failure is not retried on every check.
	list.get(ctx)
	if got := requests.Load(); got != 2 {
		t.Errorf("a get right after a failed refresh fetched again (%d requests)", got)
	}
}

// Concurrent first checks share one fetch, and all of them see the list.
func TestLanguageListConcurrentFirstUse(t *testing.T) {
	srv, requests, _ := languagesServer(t)
	list := newLanguageList(srv.URL+"/v2/check", srv.Client())

	var wg sync.WaitGroup
	var missing atomic.Int32
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !list.get(context.Background())["es"] {
				missing.Add(1)
			}
		}()
	}
	wg.Wait()
	if missing.Load() != 0 {
		t.Errorf("%d of 20 concurrent first checks got no list", missing.Load())
	}
	if got := requests.Load(); got != 1 {
		t.Errorf("20 concurrent first checks made %d requests, want 1", got)
	}
}

// A LanguageTool that never answers the list holds a check no longer than the
// list's own timeout, and the check then goes on without the list.
func TestLanguageListTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	prev := languagesTimeout
	languagesTimeout = 100 * time.Millisecond
	t.Cleanup(func() { languagesTimeout = prev })

	list := newLanguageList(srv.URL+"/v2/check", &http.Client{})
	got := make(chan map[string]bool, 1)
	go func() { got <- list.get(context.Background()) }()
	select {
	case codes := <-got:
		if codes != nil {
			t.Errorf("a list that never came: got %d codes, want none", len(codes))
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("the check still waits for the list after 2s; its %s timeout did not end the fetch", languagesTimeout)
	}
}

// A list that cannot be read is reported once when it starts failing, not on
// every retry, and again when it fails after it had recovered.
func TestLanguageListFailureIsReportedOncePerOutage(t *testing.T) {
	rec := errtracktest.Install(t)
	srv, _, down := languagesServer(t)
	list := newLanguageList(srv.URL+"/v2/check", srv.Client())
	ctx := context.Background()
	due := func() {
		list.mu.Lock()
		list.next = time.Time{}
		list.mu.Unlock()
	}

	down.Store(true)
	list.get(ctx)
	due()
	list.get(ctx)
	if got := rec.Len(); got != 1 {
		t.Fatalf("two failed reads: %d notices, want 1", got)
	}
	notice := rec.One(t)
	if notice.ErrorClass != errtrack.ClassDependencyDegraded {
		t.Errorf("ErrorClass = %q, want %q", notice.ErrorClass, errtrack.ClassDependencyDegraded)
	}
	if !strings.Contains(notice.Error.Message, "language list") {
		t.Errorf("notice %q does not say what failed", notice.Error.Message)
	}

	down.Store(false)
	due()
	list.get(ctx)
	down.Store(true)
	due()
	list.get(ctx)
	if got := rec.Len(); got != 2 {
		t.Errorf("a new outage after recovery: %d notices in all, want 2", got)
	}
}
