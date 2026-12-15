// Package llmlog searches the LLM call log (internal/llmdebug) for one
// organization or for every organization, and reads one call by its id. A
// call belongs to the org it was recorded for; a call made outside any org
// belongs to none, and an org's calls of a deleted project stay hidden from
// it. The MCP log tools and the AI and MT "Logs" tabs read it here.
package llmlog

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/llmdebug"
)

// ErrNotFound is a job, file or project that is missing or belongs to another
// org: the two look the same to the caller.
var ErrNotFound = errors.New("not found")

// ErrNoLog means the server keeps no LLM call log.
var ErrNoLog = errors.New("this server keeps no LLM call log")

// Kinds are the call kinds a query may ask for.
var Kinds = []string{llmdebug.KindMT, llmdebug.KindQE, llmdebug.KindAPE, llmdebug.KindExtension}

// ValidKind reports whether k is one of Kinds.
func ValidKind(k string) bool { return slices.Contains(Kinds, k) }

// Querier is the slice of the database the search needs.
type Querier interface {
	GetJobTenant(ctx context.Context, arg db.GetJobTenantParams) (db.Job, error)
	GetFileTenant(ctx context.Context, arg db.GetFileTenantParams) (db.File, error)
	GetProject(ctx context.Context, arg db.GetProjectParams) (db.Project, error)
	ListTenantFileIDsIn(ctx context.Context, arg db.ListTenantFileIDsInParams) ([]int64, error)
	GetLLMLogTargetTenant(ctx context.Context, arg db.GetLLMLogTargetTenantParams) (int64, error)
	ListProjectFileIDs(ctx context.Context, projectID int64) ([]int64, error)
}

// Query narrows the log. Zero fields match everything.
type Query struct {
	JobID, FileID, ProjectID int64
	Kinds                    []string
	From, To                 time.Time
	// Before is a page cursor: the Next of a previous result.
	Before uint64
	// GroupBy is "", llmdebug.GroupByJob or llmdebug.GroupByFile.
	GroupBy string
	// Limit is the page size (calls) or the group cap; the caller clamps it.
	Limit int
}

// Result is one page of calls, newest first, or the groups when GroupBy is set.
type Result struct {
	Entries     []llmdebug.Entry
	Groups      []llmdebug.Group
	TotalGroups int
	// Next is the cursor for the next page, 0 when there is none.
	Next uint64
	// Oldest is the time of the oldest call the log still holds, whatever the
	// filters; zero when the log is empty.
	Oldest time.Time
	// Partial is true when the log could not be read in full in time.
	Partial bool
}

// Service searches one log.
type Service struct {
	q   Querier
	log llmdebug.Log
}

// New returns a service over log; a nil log answers ErrNoLog.
func New(q Querier, log llmdebug.Log) *Service { return &Service{q: q, log: log} }

// Enabled reports whether the server keeps a log.
func (s *Service) Enabled() bool { return s != nil && s.log != nil }

// ForTenant is the org's own calls. A job, file or project of another org is
// ErrNotFound.
func (s *Service) ForTenant(ctx context.Context, tenantID int64, in Query) (Result, error) {
	if !s.Enabled() {
		return Result{}, ErrNoLog
	}
	if err := s.checkIDs(ctx, tenantID, in); err != nil {
		return Result{}, err
	}
	entries, complete := s.log.TenantSnapshot(ctx, tenantID)
	entries, err := s.liveFiles(ctx, tenantID, entries)
	if err != nil {
		return Result{}, err
	}
	return s.search(ctx, in, entries, complete)
}

// liveFiles drops the calls whose file is not the org's or is in a deleted
// project. A call without a file stays.
func (s *Service) liveFiles(ctx context.Context, tenantID int64, entries []llmdebug.Entry) ([]llmdebug.Entry, error) {
	ids := llmdebug.FileIDs(entries)
	if len(ids) == 0 {
		return entries, nil
	}
	live, err := s.q.ListTenantFileIDsIn(ctx, db.ListTenantFileIDsInParams{Ids: ids, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("own llm log files: %w", err)
	}
	keep := make(map[int64]bool, len(live))
	for _, id := range live {
		keep[id] = true
	}
	out := entries[:0:0]
	for _, e := range entries {
		if e.FileID == 0 || keep[e.FileID] {
			out = append(out, e)
		}
	}
	return out, nil
}

// Call is one of the org's calls by its id. A call of another org, or one the
// log no longer keeps, is ErrNotFound.
func (s *Service) Call(ctx context.Context, tenantID int64, id string) (llmdebug.Entry, error) {
	if !s.Enabled() {
		return llmdebug.Entry{}, ErrNoLog
	}
	e, err := s.log.Call(ctx, id)
	if errors.Is(err, llmdebug.ErrCallNotFound) || (err == nil && e.TenantID != tenantID) {
		return llmdebug.Entry{}, ErrNotFound
	}
	if err != nil {
		return llmdebug.Entry{}, fmt.Errorf("read llm call: %w", err)
	}
	kept, err := s.liveFiles(ctx, tenantID, []llmdebug.Entry{e})
	if err != nil {
		return llmdebug.Entry{}, err
	}
	if len(kept) == 0 {
		return llmdebug.Entry{}, ErrNotFound
	}
	return e, nil
}

// All is every org's calls, for the support team only.
func (s *Service) All(ctx context.Context, in Query) (Result, error) {
	if !s.Enabled() {
		return Result{}, ErrNoLog
	}
	if in.JobID == 0 && in.FileID == 0 && in.ProjectID == 0 {
		entries, complete := s.log.Snapshot(ctx)
		return s.search(ctx, in, entries, complete)
	}
	// A search for one job, file or project reads its org's calls, which
	// reach further back than the newest calls of every org.
	tenantID, err := s.q.GetLLMLogTargetTenant(ctx, db.GetLLMLogTargetTenantParams{JobID: in.JobID, FileID: in.FileID, ProjectID: in.ProjectID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, ErrNotFound
	}
	if err != nil {
		return Result{}, fmt.Errorf("llm log target org: %w", err)
	}
	entries, complete := s.log.TenantSnapshot(ctx, tenantID)
	return s.search(ctx, in, entries, complete)
}

func (s *Service) checkIDs(ctx context.Context, tenantID int64, in Query) error {
	var err error
	if in.JobID != 0 {
		_, err = s.q.GetJobTenant(ctx, db.GetJobTenantParams{ID: in.JobID, TenantID: tenantID})
	}
	if err == nil && in.FileID != 0 {
		_, err = s.q.GetFileTenant(ctx, db.GetFileTenantParams{ID: in.FileID, TenantID: tenantID})
	}
	if err == nil && in.ProjectID != 0 {
		_, err = s.q.GetProject(ctx, db.GetProjectParams{ID: in.ProjectID, TenantID: tenantID})
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("check llm log ids: %w", err)
	}
	return nil
}

// search filters a newest-first snapshot.
func (s *Service) search(ctx context.Context, in Query, entries []llmdebug.Entry, complete bool) (Result, error) {
	f := llmdebug.Filter{JobID: in.JobID, FileID: in.FileID, Kinds: in.Kinds, From: in.From, To: in.To, Before: in.Before}
	out := Result{Partial: !complete}
	if n := len(entries); n > 0 {
		out.Oldest = entries[n-1].Time
	}

	if in.ProjectID != 0 {
		ids, err := s.q.ListProjectFileIDs(ctx, in.ProjectID)
		if err != nil {
			return Result{}, fmt.Errorf("project llm log files: %w", err)
		}
		f.FileIDs = intersect(f.FileIDs, ids)
	}

	if in.GroupBy != "" {
		out.Groups, out.TotalGroups = llmdebug.Groups(entries, f, in.GroupBy, in.Limit)
		return out, nil
	}
	out.Entries, out.Next = llmdebug.Page(entries, f, in.Limit)
	return out, nil
}

// intersect narrows set (nil = everything) to ids.
func intersect(set map[int64]bool, ids []int64) map[int64]bool {
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if set == nil || set[id] {
			out[id] = true
		}
	}
	return out
}
