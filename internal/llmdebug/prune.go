package llmdebug

// Retention for the persisted LLM call log: each org keeps its last calls.
//
// Objects are immutable and their keys carry their call count (keys.go), so
// the prune counts an org's calls from the listing alone and deletes whole
// objects older than the newest Keep calls; nothing is ever rewritten. An org
// keeps between Keep and Keep plus one batch of calls, none older than MaxAge.
// The folder of an org that no longer exists, or is being deleted, goes
// whole. The cross-org feed's markers are kept for the newest platformWindow
// calls of objects that stay. Objects directly under <prefix>/<YYYY-MM-DD>/
// are not per-org keys and are deleted.
//
// The asynq task type lives in this package rather than internal/worker,
// following the convention that a scheduled task belongs to its own
// domain (see internal/notification/scheduled.go).

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/logging"
)

// TaskDebugLogPrune is the asynq task type for the hourly retention sweep.
// Producer: asynq.Scheduler in cmd/server/main.go. Consumer: Pruner.HandlePrune.
const TaskDebugLogPrune = "scheduler:llm-debug-prune"

// NewPruneTask returns the task the scheduler enqueues every hour. No payload — the
// Pruner holds its own configuration.
func NewPruneTask() *asynq.Task {
	return asynq.NewTask(TaskDebugLogPrune, nil)
}

// pruneStore is the storage seam for retention — list + delete, nothing else.
// *file.Storage satisfies it. ListFolders returns the folders directly under
// prefix, each ending in "/".
type pruneStore interface {
	ListKeys(ctx context.Context, prefix string) ([]string, error)
	ListFolders(ctx context.Context, prefix string) ([]string, error)
	DeleteKeys(ctx context.Context, keys []string) error
}

// LiveTenants returns the ids among ids of orgs that exist and are not being
// deleted.
type LiveTenants func(ctx context.Context, ids []int64) ([]int64, error)

// PrunerOpts configures a Pruner; the zero value is usable.
type PrunerOpts struct {
	// KeyPrefix defaults to DefaultKeyPrefix. Must match the Store's.
	KeyPrefix string
	// Keep is how many calls each org keeps; defaults to DefaultKeep.
	Keep int
	// Live, when set, decides which org folders are kept at all.
	Live LiveTenants
	// MaxAge is how long any call is kept, however few calls its org has;
	// defaults to DefaultMaxAge.
	MaxAge time.Duration
	// Now defaults to time.Now.
	Now func() time.Time
}

// DefaultMaxAge bounds how long a quiet org keeps a call. The log holds
// prompts and segment text, and a deleted project's calls are only hidden
// from its org, so they must age out even when no newer calls push them out.
const DefaultMaxAge = 30 * 24 * time.Hour

// Pruner deletes aged-out debug objects.
type Pruner struct {
	store pruneStore
	opts  PrunerOpts
}

// NewPruner returns a Pruner.
func NewPruner(store pruneStore, opts PrunerOpts) *Pruner {
	if opts.KeyPrefix == "" {
		opts.KeyPrefix = DefaultKeyPrefix
	}
	if opts.Keep <= 0 {
		opts.Keep = DefaultKeep
	}
	if opts.MaxAge <= 0 {
		opts.MaxAge = DefaultMaxAge
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Pruner{store: store, opts: opts}
}

// Prune deletes what each org no longer keeps and returns how many objects
// were removed. It lists and cleans one org folder at a time, so its memory
// grows with the largest org, not with the number of orgs; only the feed's
// markers, bounded by the call rate, are held across folders.
func (p *Pruner) Prune(ctx context.Context) (int, error) {
	prefix := p.opts.KeyPrefix
	deleted := 0
	del := func(keys []string) error {
		if len(keys) == 0 {
			return nil
		}
		if err := p.store.DeleteKeys(ctx, keys); err != nil {
			return err
		}
		deleted += len(keys)
		return nil
	}

	if err := p.pruneDateFolders(ctx, del); err != nil {
		return deleted, err
	}

	// The markers name their objects; each folder pass below tells which of
	// those objects stay.
	markerKeys, err := p.store.ListKeys(ctx, feedPrefix(prefix))
	if err != nil {
		return deleted, err
	}
	markerOf := map[string]string{} // object key → its marker
	for _, m := range markerKeys {
		if o, ok := parseFeedKey(prefix, m); ok {
			markerOf[o.key] = m
		}
	}
	kept := map[string]bool{} // object keys that have a marker and stay

	folders, err := p.store.ListFolders(ctx, allTenantsPrefix(prefix))
	if err != nil {
		return deleted, err
	}
	gone, err := p.goneTenants(ctx, folderTenants(prefix, folders))
	if err != nil {
		return deleted, err
	}
	cutoff := p.opts.Now().Add(-p.opts.MaxAge).UnixMilli()
	parse := func(k string) (object, bool) { return parseKey(prefix, k) }
	for _, folder := range folders {
		tenant, ok := folderTenant(prefix, folder)
		if !ok {
			continue // not ours: left alone
		}
		keys, err := p.store.ListKeys(ctx, folder)
		if err != nil {
			return deleted, err
		}
		stay := map[string]bool{}
		if !gone[tenant] {
			for _, o := range newestObjects(keys, parse, p.opts.Keep) {
				if o.ms > cutoff {
					stay[o.key] = true
				}
			}
		}
		var stale []string
		for _, k := range keys {
			if _, ours := parseKey(prefix, k); !ours {
				continue // a key it cannot read is left alone
			}
			if stay[k] {
				if _, ok := markerOf[k]; ok {
					kept[k] = true
				}
				continue
			}
			stale = append(stale, k)
		}
		if err := del(stale); err != nil {
			return deleted, err
		}
	}

	// Markers of kept objects stay while they are among the feed's newest
	// calls; every other marker goes.
	var live, stale []string
	for obj, m := range markerOf {
		if kept[obj] {
			live = append(live, m)
		} else {
			stale = append(stale, m)
		}
	}
	inFeed := map[string]bool{}
	for _, o := range newestObjects(live, func(k string) (object, bool) { return parseFeedKey(prefix, k) }, platformWindow) {
		inFeed[feedKey(prefix, o)] = true
	}
	for _, m := range live {
		if !inFeed[m] {
			stale = append(stale, m)
		}
	}
	return deleted, del(stale)
}

// pruneDateFolders deletes the objects directly under <prefix>/<YYYY-MM-DD>/,
// which are not per-org keys.
func (p *Pruner) pruneDateFolders(ctx context.Context, del func([]string) error) error {
	prefix := p.opts.KeyPrefix
	top, err := p.store.ListFolders(ctx, prefix+"/")
	if err != nil {
		return err
	}
	for _, folder := range top {
		if _, err := time.Parse("2006-01-02", strings.TrimSuffix(strings.TrimPrefix(folder, prefix+"/"), "/")); err != nil {
			continue
		}
		keys, err := p.store.ListKeys(ctx, folder)
		if err != nil {
			return err
		}
		var stale []string
		for _, k := range keys {
			if isDateLayoutKey(prefix, k) {
				stale = append(stale, k)
			}
		}
		if err := del(stale); err != nil {
			return err
		}
	}
	return nil
}

// RegisterHandlers wires the prune task onto the shared asynq mux, alongside
// worker.Handler and notification.ScheduledHandler.
func (p *Pruner) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskDebugLogPrune, p.HandlePrune)
}

// HandlePrune is the asynq handler. A failure is returned so asynq retries;
// losing one sweep just means the objects go on the next one.
func (p *Pruner) HandlePrune(ctx context.Context, _ *asynq.Task) error {
	deleted, err := p.Prune(ctx)
	if err != nil {
		logging.Warn(ctx, err, "llm debug log prune failed", "llm-debug-prune-failed",
			logging.TaskType(TaskDebugLogPrune))
		return err
	}
	logging.Info(ctx, "llm debug log pruned", "llm-debug-pruned",
		logging.TaskType(TaskDebugLogPrune),
		logging.Debugf("deleted_objects", deleted),
		logging.Debugf("keep_calls", p.opts.Keep))
	return nil
}

// folderTenant reads the org id of a folder <prefix>/t/<id>/.
func folderTenant(prefix, folder string) (int64, bool) {
	rest, ok := strings.CutPrefix(folder, allTenantsPrefix(prefix))
	if !ok {
		return 0, false
	}
	idPart, ok := strings.CutSuffix(rest, "/")
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(idPart, 10, 64)
	if err != nil || id < 0 || strconv.FormatInt(id, 10) != idPart {
		return 0, false
	}
	return id, true
}

// folderTenants returns the org ids of the folders it can read.
func folderTenants(prefix string, folders []string) []int64 {
	var ids []int64
	for _, f := range folders {
		if id, ok := folderTenant(prefix, f); ok {
			ids = append(ids, id)
		}
	}
	return ids
}

// goneTenants returns the orgs among ids that Live does not return. Folder 0
// belongs to no org and is never gone.
func (p *Pruner) goneTenants(ctx context.Context, ids []int64) (map[int64]bool, error) {
	gone := map[int64]bool{}
	if p.opts.Live == nil {
		return gone, nil
	}
	var ask []int64
	for _, id := range ids {
		if id != 0 {
			ask = append(ask, id)
		}
	}
	if len(ask) == 0 {
		return gone, nil
	}
	live, err := p.opts.Live(ctx, ask)
	if err != nil {
		return nil, fmt.Errorf("live tenants: %w", err)
	}
	alive := map[int64]bool{}
	for _, id := range live {
		alive[id] = true
	}
	for _, id := range ask {
		gone[id] = !alive[id]
	}
	return gone, nil
}

// isDateLayoutKey reports a key <prefix>/<YYYY-MM-DD>/<name>.
func isDateLayoutKey(prefix, key string) bool {
	rest, ok := strings.CutPrefix(key, prefix+"/")
	if !ok {
		return false
	}
	datePart, name, ok := strings.Cut(rest, "/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return false
	}
	_, err := time.Parse("2006-01-02", datePart)
	return err == nil
}
