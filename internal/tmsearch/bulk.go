package tmsearch

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/elastic/go-elasticsearch/v9/esapi"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/langcode"
)

// doc is one TM entry as the index holds it. Status and ProjectID let a
// lookup skip another project's pending entries (searchBody); the index holds
// the project of a pending entry only, as a confirmed one is every project's.
type doc struct {
	ID, TMID, TenantID int64
	SourceLang         string
	TargetLang         string
	SourceText         string
	TargetText         string
	Status             string
	ProjectID          *int64
}

// source is the document body. The language codes are stored as base codes:
// a lookup matches sublanguages, like the exact lookup in Postgres.
func (d doc) source() map[string]any {
	return map[string]any{
		"tenant_id":   d.TenantID,
		"tm_id":       d.TMID,
		"src_base":    baseCode(d.SourceLang),
		"tgt_base":    baseCode(d.TargetLang),
		"source_text": d.SourceText,
		"target_text": d.TargetText,
		"status":      d.Status,
		"project_id":  d.pendingProject(),
		"doc_schema":  schemaVersion,
	}
}

// writeOp indexes doc, or deletes entry id from TM tmID's routing.
type writeOp struct {
	delete bool
	doc    doc   // when indexing
	id     int64 // when deleting
	tmID   int64 // when deleting
}

func indexOp(d doc) writeOp { return writeOp{doc: d} }

func deleteOp(id, tmID int64) writeOp { return writeOp{delete: true, id: id, tmID: tmID} }

// outcome is one op's result across every target index.
type outcome int

const (
	outcomeOK outcome = iota
	// outcomeRetry: the index could not take it now (overloaded, a shard
	// error); the op is tried again as is.
	outcomeRetry
	// outcomeRejected: the index refused the document itself.
	outcomeRejected
)

// worse keeps the more serious of two outcomes of the same op.
func worse(a, b outcome) outcome { return max(a, b) }

// bulkMode is how a bulk resolves a write against what the index holds.
type bulkMode int

const (
	// bulkLatest: the drain. It writes the row as it is now, after every
	// earlier write of the same document, so its write always wins.
	bulkLatest bulkMode = iota
	// bulkIfAbsent: the backfill. Its documents carry external version 0, so
	// one the drain already wrote, or deleted moments ago, is left alone.
	bulkIfAbsent
)

// bulk writes ops to each target index and returns each op's outcome. An
// error means no outcome is known: the transport failed or the response did
// not parse, and every op must be tried again.
func (c *Client) bulk(ctx context.Context, targets []string, ops []writeOp, mode bulkMode) ([]outcome, error) {
	out := make([]outcome, len(ops))
	for _, target := range targets {
		res, err := c.bulkOne(ctx, target, ops, mode)
		if err != nil {
			return nil, err
		}
		for i := range out {
			out[i] = worse(out[i], res[i])
		}
	}
	return out, nil
}

func (c *Client) bulkOne(ctx context.Context, target string, ops []writeOp, mode bulkMode) ([]outcome, error) {
	lines := make([]any, 0, 2*len(ops))
	for _, o := range ops {
		if o.delete {
			lines = append(lines, map[string]any{"delete": map[string]any{
				"_index": target, "_id": strconv.FormatInt(o.id, 10), "routing": strconv.FormatInt(o.tmID, 10),
			}})
			continue
		}
		meta := map[string]any{
			"_index": target, "_id": strconv.FormatInt(o.doc.ID, 10), "routing": strconv.FormatInt(o.doc.TMID, 10),
		}
		if mode == bulkIfAbsent {
			meta["version"], meta["version_type"] = 0, "external"
		}
		lines = append(lines, map[string]any{"index": meta}, o.doc.source())
	}
	body, err := ndjson(lines)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Items []map[string]struct {
			Status int `json:"status"`
			Error  *struct {
				Type string `json:"type"`
			} `json:"error"`
		} `json:"items"`
	}
	if err := c.do(ctx, bulkTimeout, esapi.BulkRequest{Body: body}, &resp); err != nil {
		return nil, err
	}
	if len(resp.Items) != len(ops) {
		return nil, fmt.Errorf("elasticsearch: bulk answered %d items for %d ops", len(resp.Items), len(ops))
	}
	out := make([]outcome, len(ops))
	for i, item := range resp.Items {
		for _, r := range item { // one key: "index" or "delete"
			out[i] = itemOutcome(ops[i], r.Status, mode)
		}
	}
	return out, nil
}

// itemOutcome classifies one bulk item's status.
func itemOutcome(o writeOp, status int, mode bulkMode) outcome {
	switch {
	case status < 300:
		return outcomeOK
	case o.delete && status == http.StatusNotFound:
		return outcomeOK // already gone
	case mode == bulkIfAbsent && status == http.StatusConflict:
		return outcomeOK // the drain's newer write stands
	case status == http.StatusTooManyRequests || status >= 500:
		return outcomeRetry
	default:
		return outcomeRejected
	}
}

// baseCode is the language subtag the index filters on. Both sides of a match
// go through it, so a mixed-case or underscored legacy code still meets its
// normalized form.
func baseCode(code string) string { return langcode.BaseLang(langcode.Normalize(code)) }

// pendingProject is the project the index holds for the entry: a pending
// entry's own, none for a confirmed one.
func (d doc) pendingProject() *int64 {
	if d.Status != string(db.TmEntryStatusPending) {
		return nil
	}
	return d.ProjectID
}
