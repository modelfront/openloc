package spellcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"openloc/internal/errtrack"
	"openloc/internal/langcode"
	"openloc/internal/logging"
)

// LanguageStatus says how the language a text was checked in relates to the
// language asked for.
type LanguageStatus string

const (
	// LanguageExact: LanguageTool has rules for the language as asked.
	LanguageExact LanguageStatus = "exact"
	// LanguageFallback: LanguageTool has no rules for the locale, so the plain
	// language's rules are used (Spanish for es-US).
	LanguageFallback LanguageStatus = "fallback"
	// LanguageUnsupported: LanguageTool has no rules for the language at all;
	// nothing is checked.
	LanguageUnsupported LanguageStatus = "unsupported"
)

// Language is the language a check ran in, as the API reports it. Codes are
// the app's own (langcode.Normalize), not LanguageTool's.
type Language struct {
	Requested string         `json:"requested"`
	Used      string         `json:"used"`
	Status    LanguageStatus `json:"status"`
	// lt is the code sent to LanguageTool; empty when unsupported.
	lt string
}

func unsupportedLanguage(requested string) Language {
	return Language{Requested: requested, Status: LanguageUnsupported}
}

func checkedIn(requested, lt string, status LanguageStatus) Language {
	return Language{Requested: requested, Used: langcode.Normalize(lt), Status: status, lt: lt}
}

// resolveLanguage picks the LanguageTool code a text in `code` is checked in.
// With LanguageTool's own list (`known`): the locale's code when listed, else
// the plain language (es-US → es, through ltDefaultVariants where the bare
// code spell-checks nothing: de-LI → de-DE), else nothing. Without the list
// the mapping decides, and a refusal from LanguageTool moves the check on
// (refusedLanguage). A script subtag is never checked as asked: LanguageTool
// has no script codes, so toLTLanguage drops it.
func resolveLanguage(code string, known map[string]bool) Language {
	requested := langcode.Normalize(code)
	if requested == "" {
		return unsupportedLanguage("")
	}
	own := toLTLanguage(requested)
	if known == nil || known[own] {
		status := LanguageExact
		if hasScript(requested) {
			status = LanguageFallback
		}
		return checkedIn(requested, own, status)
	}
	if plain := plainLTLanguage(requested); plain != own && known[plain] {
		return checkedIn(requested, plain, LanguageFallback)
	}
	return unsupportedLanguage(requested)
}

// refusedLanguage is what a check moves on to when LanguageTool refuses
// lang's code: the plain language when that is another code, else nothing.
func refusedLanguage(lang Language) Language {
	if plain := plainLTLanguage(lang.Requested); lang.lt != "" && plain != lang.lt {
		return checkedIn(lang.Requested, plain, LanguageFallback)
	}
	return unsupportedLanguage(lang.Requested)
}

// plainLTLanguage is the LanguageTool code of a code's plain language.
func plainLTLanguage(requested string) string {
	return toLTLanguage(langcode.BaseLang(requested))
}

// hasScript reports a script subtag ("zh-hans") in a normalized code.
func hasScript(normalized string) bool {
	parts := strings.Split(normalized, "-")
	return len(parts) > 1 && len(parts[1]) == 4
}

// LanguageTool's wording when asked to check a language code it does not have
// (a 400). Any other non-200 answer stays an error.
const ltUnknownLanguage = "is not a language code known to LanguageTool"

var errUnsupportedLanguage = errors.New("spellcheck: LanguageTool does not know the language")

const (
	languagesRefresh = time.Hour
	// A failed fetch is tried again after this, not on every check.
	languagesRetry   = time.Minute
	languagesMaxBody = 1 << 20
)

// languagesTimeout bounds one fetch of the list; a var so a test can shorten it.
var languagesTimeout = 5 * time.Second

// languageList is LanguageTool's own list of language codes
// (GET /v2/languages), fetched on first use and refreshed hourly. A stale list
// keeps serving while a fetch fails.
type languageList struct {
	url  string // "" when it cannot be derived from the check URL: never fetched
	http *http.Client

	mu       sync.Mutex
	codes    map[string]bool
	next     time.Time
	fetching chan struct{} // closed when the running fetch ends
	failing  bool          // the last fetch failed; reported once per outage
}

func newLanguageList(checkURL string, client *http.Client) *languageList {
	return &languageList{url: languagesURL(checkURL), http: client}
}

// languagesURL derives …/v2/languages from the …/v2/check URL; "" when the
// URL does not end in /check.
func languagesURL(checkURL string) string {
	u, err := url.Parse(checkURL)
	if err != nil {
		return ""
	}
	p := strings.TrimSuffix(u.Path, "/")
	if path.Base(p) != "check" {
		return ""
	}
	u.Path = path.Join(path.Dir(p), "languages")
	u.RawQuery = ""
	return u.String()
}

// get returns the codes LanguageTool lists, nil while the list is unknown.
func (l *languageList) get(ctx context.Context) map[string]bool {
	if l.url == "" {
		return nil
	}
	l.mu.Lock()
	if time.Now().Before(l.next) {
		codes := l.codes
		l.mu.Unlock()
		return codes
	}
	if l.fetching == nil {
		done := make(chan struct{})
		l.fetching = done
		l.mu.Unlock()
		l.refresh(ctx, done)
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.codes
	}
	done, codes := l.fetching, l.codes
	l.mu.Unlock()
	if codes != nil {
		return codes
	}
	select {
	case <-done:
	case <-ctx.Done():
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.codes
}

func (l *languageList) refresh(ctx context.Context, done chan struct{}) {
	var codes map[string]bool
	var err error
	newOutage := false
	defer func() {
		l.mu.Lock()
		if err == nil && codes != nil {
			l.codes = codes
			l.next = time.Now().Add(languagesRefresh)
			l.failing = false
		} else {
			l.next = time.Now().Add(languagesRetry)
			newOutage = !l.failing
			l.failing = true
		}
		l.fetching = nil
		close(done)
		l.mu.Unlock()
		if newOutage {
			reportListUnavailable(ctx, err)
		}
	}()
	// Others may wait on this fetch, so the caller leaving must not cut it.
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), languagesTimeout)
	defer cancel()
	codes, err = l.fetch(fetchCtx)
	if err != nil {
		logging.Warn(ctx, err, "spell check language list unavailable", "spellcheck-languages-unavailable")
	}
}

// reportListUnavailable sends one notice when the list starts failing: checks
// keep answering, each locale LanguageTool lacks now costs a refused request,
// and nothing else would show it.
func reportListUnavailable(ctx context.Context, err error) {
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{
		Class:     errtrack.ClassDependencyDegraded,
		Message:   "spell check cannot read LanguageTool's language list",
		Subsystem: "spellcheck",
		Event:     "languages-unavailable",
	})
}

func (l *languageList) fetch(ctx context.Context) (map[string]bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := l.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("spellcheck: reaching LanguageTool: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, languagesMaxBody))
	if err != nil {
		return nil, fmt.Errorf("spellcheck: reading LanguageTool languages: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &statusError{status: resp.StatusCode, body: truncate(string(body), 200)}
	}
	var list []struct {
		LongCode string `json:"longCode"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("spellcheck: parsing LanguageTool languages: %w", err)
	}
	codes := make(map[string]bool, len(list))
	for _, entry := range list {
		if entry.LongCode != "" {
			codes[entry.LongCode] = true
		}
	}
	if len(codes) == 0 {
		return nil, errors.New("spellcheck: LanguageTool listed no languages")
	}
	return codes, nil
}
