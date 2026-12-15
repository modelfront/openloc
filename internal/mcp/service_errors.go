package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/comments"
	"openloc/internal/hold"
	"openloc/internal/httputil"
	"openloc/internal/job"
	"openloc/internal/logging"
	"openloc/internal/metrics"
	"openloc/internal/parser"
	"openloc/internal/pipeline"
	"openloc/internal/planlimit"
	"openloc/internal/project"
	"openloc/internal/projectarchive"
	"openloc/internal/settings"
	"openloc/internal/taskedit"
	"openloc/internal/translation"
)

// serviceErr maps an error from a service shared with REST onto the MCP error
// kinds: not-found stays opaque, the typed client messages (a held segment
// names its holder) are written for users and safe to show the model, a
// concurrent edit is errConflict, a busy server is errLimited, and anything
// else is internal (logged, reduced to a generic message).
func serviceErr(err error, what string) error {
	if err == nil {
		return nil
	}
	var qaBlock *translation.QABlockedError
	var locked *taskedit.LockedError
	var held *hold.HeldError
	switch {
	case errors.As(err, &locked):
		return invalidf("%s", locked.Message)
	case errors.Is(err, projectarchive.ErrArchived):
		return invalidf("%s", projectarchive.Message)
	case errors.As(err, &held):
		// The holder is a member of the caller's own organization.
		return invalidf("%s", held.Error())
	case errors.Is(err, pgx.ErrNoRows), errors.Is(err, comments.ErrNotFound):
		return errNotFound
	case errors.Is(err, settings.ErrTMProfileLinked):
		return invalidf("%s — detach the project from its TM profile in the app first", settings.ErrTMProfileLinked.Error())
	case errors.Is(err, project.ErrValidation):
		return invalidf("%s", trimValidation(err))
	case errors.As(err, &qaBlock):
		msgs := make([]string, 0, len(qaBlock.Issues))
		ignorable := false
		for _, is := range qaBlock.Issues {
			if is.Severity == "error" {
				msgs = append(msgs, is.Message)
				ignorable = ignorable || is.CheckType != translation.SourceTagsCheckType
			}
		}
		if !ignorable {
			// A tag the source does not have is not a stored finding.
			return invalidf("QA errors block confirming this segment: %s. Remove the tag; this check cannot be ignored.", strings.Join(msgs, "; "))
		}
		return invalidf("QA errors block confirming this segment: %s. Fix the text, or ignore a false positive with openloc_ignore_qa_finding.", strings.Join(msgs, "; "))
	case errors.Is(err, translation.ErrEmptyTarget):
		return invalidf("this segment has no translation to confirm; pass text")
	case errors.Is(err, translation.ErrLocked):
		return invalidf("segment is locked — it must be unlocked first")
	case errors.Is(err, translation.ErrPastClearStep), errors.Is(err, job.ErrRunInterrupted):
		return invalidf("%s", err.Error())
	case errors.Is(err, translation.ErrConflict):
		return errConflict
	case errors.Is(err, parser.ErrBusy):
		// A load condition, not a failure: the call can be made again.
		return errLimited{parser.ErrBusy.Error()}
	case errors.Is(err, metrics.ErrBusy):
		return errLimited{metrics.BusyMessage}
	}
	for _, as := range []func(error) (string, bool){httputil.AsClientError, httputil.AsConflictError, httputil.AsForbiddenError, planlimit.Message} {
		if msg, ok := as(err); ok {
			return invalidf("%s", msg)
		}
	}
	// A vendor outage, an extension failure or a TM search that could not run
	// is worded for the user too; the REST answer is a 502 or a 503. The tool
	// call logs it (logReportedFailure).
	if msg, ok := pipeline.ReportedFailureMessage(err); ok {
		return errInvalid{msg: msg, cause: err}
	}
	return fmt.Errorf("%s: %w", what, err)
}

// logReportedFailure logs a vendor outage, an extension failure or an
// unavailable TM search that a tool answers with its worded message: the REST
// twin answers 5xx and is reported, so the MCP path must leave a trace too.
func logReportedFailure(ctx context.Context, err error, tool string) {
	if _, ok := pipeline.ReportedFailureMessage(err); ok {
		logging.Error(ctx, err, "MCP tool hit a vendor or integration failure", "mcp-tool-vendor-failed", logging.Label("tool", tool))
	}
}
