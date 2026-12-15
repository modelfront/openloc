package portal

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/httputil"
	"openloc/internal/label"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
	"openloc/internal/wordcount"
)

// TextTranslator translates a text on the spot, without a project.
type TextTranslator interface {
	TranslateText(ctx context.Context, in pipeline.TextInput) (pipeline.TextOutput, error)
}

// textParallel is how many target languages of one text are translated at
// once.
const textParallel = 4

// usageWriteTimeout bounds the usage write, which outlives the request.
const usageWriteTimeout = 5 * time.Second

// TextInput is a text to translate into one or more languages.
type TextInput struct {
	SetupID int64    `json:"setup_id"`
	Source  string   `json:"source"`
	Targets []string `json:"targets"`
	Text    string   `json:"text"`
}

// TextResult is a text's translations, one per target language, in the order
// asked for.
type TextResult struct {
	SourceLanguage string            `json:"source_language"`
	SetupID        int64             `json:"setup_id"`
	WordCount      int               `json:"word_count"`
	Translations   []TextTranslation `json:"translations"`
}

// TextTranslation is one language of a text: its translation, or why it
// failed.
type TextTranslation struct {
	Language string `json:"language"`
	Status   string `json:"status"`
	Text     string `json:"text,omitempty"`
	Error    string `json:"error,omitempty"`
}

// TranslateText translates a text into each target language with the setup's
// TMs, term bases and MT router, and returns the translations. No project is
// made and the portal keeps no copy of the text: only a usage row per
// language (who, the pair, the size). A language that fails says why; the
// others still come back.
func (s *Service) TranslateText(ctx context.Context, tr TextTranslator, tenantID, userID int64, in TextInput) (TextResult, error) {
	if err := s.requireReady(ctx, tenantID); err != nil {
		return TextResult{}, err
	}
	if err := checkText(in.Text); err != nil {
		return TextResult{}, err
	}
	tmpl, err := s.resolveSetup(ctx, tenantID, userID, in.SetupID, forText)
	if err != nil {
		return TextResult{}, err
	}
	source, targets, err := checkLanguages(tmpl, in.Source, in.Targets)
	if err != nil {
		return TextResult{}, err
	}

	counting, err := wordcount.ForTenant(ctx, s.q, tenantID)
	if err != nil {
		return TextResult{}, err
	}
	words := wordcount.CountWords(in.Text, counting)
	domain, err := label.TemplateDomain(ctx, s.q, tenantID, tmpl.ID)
	if err != nil {
		return TextResult{}, err
	}
	out := TextResult{SourceLanguage: source, SetupID: tmpl.ID, WordCount: words, Translations: make([]TextTranslation, len(targets))}
	var wg sync.WaitGroup
	slots := make(chan struct{}, textParallel)
	for i, target := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			// Out of reach of the HTTP recoverer: a panic in an engine fails
			// this language instead of the whole process.
			defer func() {
				if rec := recover(); rec != nil {
					errtrack.CapturePanic(ctx, rec, "portal", "text-translate")
					out.Translations[i] = TextTranslation{Language: target, Status: StatusFailed, Error: "Machine translation failed for this language."}
				}
			}()
			res, err := tr.TranslateText(ctx, pipeline.TextInput{
				TenantID: tenantID, SettingsProfileID: tmpl.SettingsProfileID,
				SourceLang: source, TargetLang: target, Text: in.Text, Domain: domain,
			})
			if err != nil {
				out.Translations[i] = TextTranslation{Language: target, Status: StatusFailed, Error: textFailure(ctx, err, target)}
				return
			}
			out.Translations[i] = TextTranslation{Language: target, Status: StatusDone, Text: res.Text}
			// The engine has done the work: the count is written even when the
			// client has gone away.
			uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), usageWriteTimeout)
			defer cancel()
			if err := s.q.InsertPortalTextUsage(uctx, db.InsertPortalTextUsageParams{
				TenantID: tenantID, UserID: &userID, TemplateID: &tmpl.ID,
				SourceLanguage: source, TargetLanguage: target,
				Words: int32(words), Characters: int32(utf8.RuneCountInString(in.Text)), Segments: int32(res.Segments),
				Engine: textEngine(res),
			}); err != nil {
				// The translation is made and returned; only the count is lost.
				logging.Error(ctx, err, "portal: text usage not recorded", "portal-text-usage-failed")
				errtrack.Capture(ctx, err, errtrack.CaptureOptions{
					Class: errtrack.ClassStateWriteFailed, Message: "portal text usage not recorded",
					Subsystem: "portal", Event: "text-usage",
				})
			}
		}()
	}
	wg.Wait()

	if err := s.q.UpsertPortalUserPref(ctx, db.UpsertPortalUserPrefParams{
		TenantID: tenantID, UserID: userID, LastTemplateID: &tmpl.ID,
	}); err != nil {
		logging.Warn(ctx, err, "portal: last setup not saved", "portal-last-setup-failed")
	}
	return out, nil
}

// textEngine is the kind of engine that made a text: "mt", "ai", or nil when
// the TMs covered all of it.
func textEngine(res pipeline.TextOutput) *string {
	if res.EngineName == "" {
		return nil
	}
	kind := "mt"
	if res.AIEngine {
		kind = "ai"
	}
	return &kind
}

// TakeText spends one of the user's text translations; false, with the wait,
// when they are used up for now.
func (s *Service) TakeText(userID int64) (bool, time.Duration) {
	return s.texts.Take(userID)
}

// checkText refuses an empty text, one that is not UTF-8, and one longer than
// a request can translate on the spot.
func checkText(text string) error {
	switch {
	case strings.TrimSpace(text) == "":
		return httputil.NewClientError("paste some text to translate")
	case !utf8.ValidString(text):
		return httputil.NewClientError("text must be UTF-8")
	case utf8.RuneCountInString(text) > MaxTextChars:
		return httputil.NewClientError(fmt.Sprintf("text is longer than %d characters; send it as a file", MaxTextChars))
	}
	return nil
}

// textFailure says why a language of a text failed, and what to do. The
// engine's own reason is shown only when it is safe for people to read.
func textFailure(ctx context.Context, err error, target string) string {
	const hint = " Try another portal setup, or ask your admin."
	var outage *pipeline.VendorOutageError
	switch {
	case errors.Is(err, pipeline.ErrNoTextEngine):
		return "This portal setup has no machine translation engine for this language." + hint
	case errors.As(err, &outage):
		return outage.Message + " Try again later."
	}
	if msg, ok := httputil.AsClientError(err); ok {
		return msg + hint
	}
	if errors.Is(err, context.Canceled) {
		// The client went away; nobody reads this answer.
		return "Machine translation was cancelled."
	}
	logging.Error(ctx, err, "portal: text translation failed", "portal-text-failed", logging.Langs("", target)...)
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{
		Class: errtrack.ClassTextTranslateFailed, Message: "portal text translation failed",
		Subsystem: "portal", Event: "text-translate",
	})
	return "Machine translation failed for this language." + hint
}
