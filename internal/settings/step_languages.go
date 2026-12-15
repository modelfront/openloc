package settings

// Which target languages a workflow step runs for. A project's jobs are
// file × target language, and a job gets a task for a step only when the step
// runs for its language, so a job's steps are a subset of the project's, in
// the same order. Every reader that asks "the job's first / next / last step"
// goes by the job's own tasks, never by the project's step list.

import (
	"fmt"
	"slices"
	"sort"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
)

// The values of workflow_steps.language_scope.
const (
	// ScopeAll: the step runs for every target language.
	ScopeAll = "all"
	// ScopeOnly: the step runs for the listed languages and no other, so a
	// language added to the project later is outside it.
	ScopeOnly = "only"
	// ScopeExcept: the step runs for every target language but the listed
	// ones, so a language added to the project later is inside it.
	ScopeExcept = "except"
)

// StepRunsFor reports whether a job of targetLanguage gets a task for step.
func StepRunsFor(step db.WorkflowStep, targetLanguage string) bool {
	return scopeRunsFor(step.LanguageScope, step.ScopeLanguages, targetLanguage)
}

func scopeRunsFor(scope string, langs []string, targetLanguage string) bool {
	if scope != ScopeOnly && scope != ScopeExcept {
		return true
	}
	listed := slices.Contains(langs, langcode.Normalize(targetLanguage))
	return listed == (scope == ScopeOnly)
}

// StepsFor returns the steps that run for targetLanguage, in order: the
// workflow a job of that language walks.
func StepsFor(steps []db.WorkflowStep, targetLanguage string) []db.WorkflowStep {
	out := make([]db.WorkflowStep, 0, len(steps))
	for _, s := range steps {
		if StepRunsFor(s, targetLanguage) {
			out = append(out, s)
		}
	}
	return out
}

// resolveLanguageScope validates one step's scope and returns it as stored:
// the mode, and the normalized languages in a fixed order. An empty scope is
// "all"; "except" with no language is "all" too. A step keeps at least one
// language to run for: "only" needs one, and "except" may not list every
// target. allowedLangs nil means "no list to check against" (a profile that
// belongs to no project yet).
// stepPos is 1-based, matching the surrounding step error messages.
func resolveLanguageScope(stepPos int, allowedLangs map[string]bool, scope string, langs []string) (string, []string, error) {
	switch scope {
	case "", ScopeAll:
		if len(langs) > 0 {
			return "", nil, httputil.NewClientError(fmt.Sprintf("step %d: a step that runs for all languages takes no scope_languages", stepPos))
		}
		return ScopeAll, []string{}, nil
	case ScopeOnly, ScopeExcept:
	default:
		return "", nil, httputil.NewClientError(fmt.Sprintf("step %d: language_scope must be %q, %q or %q", stepPos, ScopeAll, ScopeOnly, ScopeExcept))
	}
	out := make([]string, 0, len(langs))
	for _, l := range langs {
		lang := langcode.Normalize(l)
		if lang == "" {
			return "", nil, httputil.NewClientError(fmt.Sprintf("step %d: a language scope needs target languages", stepPos))
		}
		if slices.Contains(out, lang) {
			return "", nil, httputil.NewClientError(fmt.Sprintf("step %d: target language %q is listed twice", stepPos, lang))
		}
		if allowedLangs != nil && !allowedLangs[lang] {
			return "", nil, httputil.NewClientError(fmt.Sprintf("step %d: %q is not one of this project's target languages", stepPos, lang))
		}
		out = append(out, lang)
	}
	if len(out) == 0 {
		if scope == ScopeOnly {
			return "", nil, httputil.NewClientError(fmt.Sprintf("step %d: pick at least one target language, or run the step for all languages", stepPos))
		}
		return ScopeAll, []string{}, nil
	}
	// Every listed language is a distinct target, so equal counts mean all of them.
	if scope == ScopeExcept && allowedLangs != nil && len(out) == len(allowedLangs) {
		return "", nil, httputil.NewClientError(fmt.Sprintf("step %d: the step skips every target language: leave it at least one, or remove the step", stepPos))
	}
	sort.Strings(out)
	return scope, out, nil
}

// checkEveryLanguageHasStep refuses a workflow that leaves a target language
// with no step at all: a job of that language would have no workflow.
func checkEveryLanguageHasStep(steps []resolvedStep, langs map[string]bool) error {
	var without []string
	for lang := range langs {
		runs := false
		for _, s := range steps {
			if scopeRunsFor(s.languageScope, s.scopeLanguages, lang) {
				runs = true
				break
			}
		}
		if !runs {
			without = append(without, lang)
		}
	}
	if len(without) == 0 {
		return nil
	}
	sort.Strings(without)
	return httputil.NewClientError(fmt.Sprintf("no step runs for target language %q: every target language needs at least one step", without[0]))
}

// sameScope reports whether a resolved input keeps a row's language scope.
func sameScope(e db.WorkflowStep, r resolvedStep) bool {
	return e.LanguageScope == r.languageScope && slices.Equal(e.ScopeLanguages, r.scopeLanguages)
}
