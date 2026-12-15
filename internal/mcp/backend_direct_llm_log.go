package mcp

import (
	"context"
	"errors"
	"strconv"
	"time"

	"openloc/internal/llmdebug"
	"openloc/internal/llmlog"
)

const (
	defaultLLMCallLimit = 10
	// maxLLMCallLimit is low because one call carries up to 2 × 32 KiB of text.
	maxLLMCallLimit = 20
	maxLLMGroups    = 200
)

// WireLLMLog hands the LLM call log to a backend built by
// NewDirectBackendWithPool. Without it the log tools answer that there is no
// log; the server lists them only when Deps.LLMLog is set.
func WireLLMLog(b Backend, src llmdebug.Log) {
	if d, ok := b.(*directBackend); ok {
		d.llmLog = llmlog.New(d.q, src)
	}
}

// ListLLMCalls is the caller's organization's calls (llmlog.Service.ForTenant).
// An id from another org is the same not-found as a missing one.
func (b *directBackend) ListLLMCalls(ctx context.Context, in ListLLMCallsIn) (LLMCallList, error) {
	tenantID, _ := scope(ctx)
	q, err := llmLogQuery(in)
	if err != nil {
		return LLMCallList{}, err
	}
	res, err := b.llmLog.ForTenant(ctx, tenantID, q)
	return llmCallList(res, err)
}

// SupportListLLMCalls is every organization's calls, for the support team
// (requireOperator).
func (b *directBackend) SupportListLLMCalls(ctx context.Context, in ListLLMCallsIn) (LLMCallList, error) {
	q, err := llmLogQuery(in)
	if err != nil {
		return LLMCallList{}, err
	}
	res, err := b.llmLog.All(ctx, q)
	return llmCallList(res, err)
}

// llmCallList maps a search result, or its error, onto the tool's answer.
func llmCallList(res llmlog.Result, err error) (LLMCallList, error) {
	switch {
	case errors.Is(err, llmlog.ErrNoLog):
		return LLMCallList{}, invalidf("this server keeps no LLM call log")
	case errors.Is(err, llmlog.ErrNotFound):
		return LLMCallList{}, errNotFound
	case err != nil:
		return LLMCallList{}, err
	}
	out := LLMCallList{Calls: []LLMCall{}, Groups: res.Groups, TotalGroups: res.TotalGroups, Partial: res.Partial}
	if out.Groups == nil {
		out.Groups = []llmdebug.Group{}
	}
	if !res.Oldest.IsZero() {
		out.Oldest = res.Oldest.UTC().Format(time.RFC3339)
	}
	for _, e := range res.Entries {
		out.Calls = append(out.Calls, llmCall(e))
	}
	out.Count = len(out.Calls) + len(res.Groups)
	if res.Next != 0 {
		out.NextCursor, out.HasMore = strconv.FormatUint(res.Next, 10), true
	}
	return out, nil
}

// llmLogQuery turns the arguments into a query, with messages for the model.
func llmLogQuery(in ListLLMCallsIn) (llmlog.Query, error) {
	q := llmlog.Query{JobID: in.JobID, FileID: in.FileID, ProjectID: in.ProjectID, GroupBy: in.GroupBy}
	if in.Kind != "" {
		if !llmlog.ValidKind(in.Kind) {
			return q, invalidf("kind must be mt, qe, ape or extension")
		}
		q.Kinds = []string{in.Kind}
	}
	switch in.GroupBy {
	case "":
		q.Limit = in.Limit
		if q.Limit <= 0 {
			q.Limit = defaultLLMCallLimit
		}
		q.Limit = min(q.Limit, maxLLMCallLimit)
	case llmdebug.GroupByJob, llmdebug.GroupByFile:
		q.Limit = in.Limit
		if q.Limit <= 0 || q.Limit > maxLLMGroups {
			q.Limit = maxLLMGroups
		}
	default:
		return q, invalidf("group_by must be job or file")
	}
	for _, t := range []struct {
		raw  string
		name string
		dst  *time.Time
	}{{in.From, "from", &q.From}, {in.To, "to", &q.To}} {
		if t.raw == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339, t.raw)
		if err != nil {
			return q, invalidf("%s must be an RFC 3339 time, like 2026-10-30T09:00:00Z", t.name)
		}
		*t.dst = ts
	}
	if in.Cursor != "" {
		c, err := strconv.ParseUint(in.Cursor, 10, 64)
		if err != nil || c == 0 {
			return q, invalidf("cursor must be the next_cursor of a previous response")
		}
		q.Before = c
	}
	return q, nil
}

func llmCall(e llmdebug.Entry) LLMCall {
	c := LLMCall{
		Time: e.Time.UTC().Format(time.RFC3339Nano), Kind: e.Kind, Provider: e.Provider, Model: e.Model,
		Engine: e.Engine, Step: e.Step, JobID: e.JobID, FileID: e.FileID, Project: e.Project,
		Status: e.Status, DurationMs: e.DurationMs, Error: e.Error, Segments: e.Segments, Retry: e.Retry,
		System: e.System, Context: e.Context, User: e.User, Response: e.ResponseBody,
	}
	if e.User == "" {
		c.RequestBody = e.RequestBody
	}
	return c
}
