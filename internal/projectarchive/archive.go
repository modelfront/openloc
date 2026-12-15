// Package projectarchive keeps an archived project read-only. Every route
// group that writes to a project refuses the write with RefuseWrites, the MCP
// server checks each write tool's target with Check, and the task edit guard
// and file uploads read the archive state inside their own transactions.
package projectarchive

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// Code is the refusal's machine-readable code; the frontend branches on it.
const Code = "project_archived"

// Message is the refusal a person reads.
const Message = "This project is archived and read-only. Unarchive it to make changes."

type archivedError struct{}

func (archivedError) Error() string     { return Message }
func (archivedError) StatusCode() int   { return http.StatusConflict }
func (archivedError) ErrorCode() string { return Code }

// ErrArchived refuses a write to an archived project: 409 with Code, through
// httputil.ServiceError.
var ErrArchived error = archivedError{}

// Target is what a write reaches: projects, or the files, jobs,
// translations and filtered views whose projects it changes.
type Target struct {
	ProjectIDs     []int64
	FileIDs        []int64
	JobIDs         []int64
	TranslationIDs []int64
	ViewIDs        []int64
}

// Empty reports whether the target names nothing.
func (t Target) Empty() bool {
	return len(t.ProjectIDs) == 0 && len(t.FileIDs) == 0 && len(t.JobIDs) == 0 && len(t.TranslationIDs) == 0 && len(t.ViewIDs) == 0
}

// Check returns ErrArchived when the target reaches an archived project of
// the tenant, and nil otherwise, an id outside the tenant included.
func Check(ctx context.Context, q db.Querier, tenantID int64, t Target) error {
	if t.Empty() {
		return nil
	}
	archived, err := q.AnyProjectArchived(ctx, db.AnyProjectArchivedParams{
		TenantID:       tenantID,
		ProjectIds:     orEmpty(t.ProjectIDs),
		FileIds:        orEmpty(t.FileIDs),
		JobIds:         orEmpty(t.JobIDs),
		TranslationIds: orEmpty(t.TranslationIDs),
		ViewIds:        orEmpty(t.ViewIDs),
	})
	if err != nil {
		return fmt.Errorf("check project archive state: %w", err)
	}
	if archived {
		return ErrArchived
	}
	return nil
}

// orEmpty passes a nil slice as an empty array: ANY of a NULL array is NULL,
// and NULL rows would leave the IN list unknown.
func orEmpty(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// Resolver reads the target of a request from its URL; false when the URL
// names none (a route without the parameter).
type Resolver func(*http.Request) (Target, bool)

// RefuseWrites answers 409 project_archived to every request but GET, HEAD
// and OPTIONS whose target is an archived project. Routes that must stay open
// on an archived project (unarchive, delete, a download sent as POST) are
// registered outside the group that uses it.
func RefuseWrites(q db.Querier, resolve Resolver) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			t, ok := resolve(r)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			err := Check(r.Context(), q, auth.TenantIDFromContext(r.Context()), t)
			if errors.Is(err, ErrArchived) {
				httputil.WriteCodedError(w, err)
				return
			}
			if err != nil {
				// Fails closed: a write that cannot be checked does not run.
				logging.Error(r.Context(), err, "project archive check failed", "project-archive-check-failed")
				httputil.Error(w, http.StatusInternalServerError, "failed to check the project")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ByProject, ByFile, ByJob, ByTranslation and ByView read the target from one URL
// parameter. A parameter that is absent or not a number names nothing, and
// the handler answers its own 400.
func ByProject(param string) Resolver {
	return byParam(param, func(id int64) Target { return Target{ProjectIDs: []int64{id}} })
}

func ByFile(param string) Resolver {
	return byParam(param, func(id int64) Target { return Target{FileIDs: []int64{id}} })
}

func ByJob(param string) Resolver {
	return byParam(param, func(id int64) Target { return Target{JobIDs: []int64{id}} })
}

func ByTranslation(param string) Resolver {
	return byParam(param, func(id int64) Target { return Target{TranslationIDs: []int64{id}} })
}

func ByView(param string) Resolver {
	return byParam(param, func(id int64) Target { return Target{ViewIDs: []int64{id}} })
}

func byParam(param string, target func(int64) Target) Resolver {
	return func(r *http.Request) (Target, bool) {
		if chi.URLParam(r, param) == "" {
			return Target{}, false
		}
		id, err := httputil.ParseID(r, param)
		if err != nil {
			return Target{}, false
		}
		return target(id), true
	}
}
