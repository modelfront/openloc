package cms

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/file"
	"openloc/internal/filterprofile"
	"openloc/internal/httputil"
	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/internal/planlimit"
	"openloc/internal/project"
	"openloc/internal/sliceutil"
	"openloc/pkg/extsdk"
)

const (
	// maxListPages and maxItemsListed bound one listing; a place with more
	// items needs settings that take in fewer.
	maxListPages   = 200
	maxItemsListed = 20000
)

// maxChangedPerSync caps one project. The rest stay unrecorded, so the next
// sync picks them up.
var maxChangedPerSync = 500

// Skipped is an item a run left out, with the reason users see.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type syncResult struct {
	seen, changed int
	skipped       []Skipped
	projectID     *int64
}

// changedItem is a listed item whose version is new, with what the last
// sync took in for it.
type changedItem struct {
	extsdk.Item
	// lastFileID and lastHash name the item's last file and the hash of its
	// content; nil when there is none to compare with.
	lastFileID *int64
	lastHash   *string
	resync     bool
	// syncedAt is when the item was last recorded; zero when never.
	syncedAt time.Time
}

// fetched is a changed item with its content.
type fetched struct {
	item     extsdk.Item
	filename string
	content  []byte
	hash     string
}

// Sync runs one sync of a connection now and records it as a run.
// triggeredBy is the user who asked for it; nil for a scheduled sync. A
// connection another sync holds answers ErrSyncQueued.
func (s *Service) Sync(ctx context.Context, tenantID, connID int64, triggeredBy *int64) (db.CmsRun, error) {
	// The connector's calls land in the org's LLM call log.
	ctx = llmdebug.WithMeta(ctx, llmdebug.Meta{TenantID: tenantID})
	conn, err := s.q.ClaimCMSConnectionSync(ctx, db.ClaimCMSConnectionSyncParams{
		TenantID: tenantID, ID: connID, StaleMinutes: int32(staleAfter / time.Minute),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		if _, err := s.Get(ctx, tenantID, connID); err != nil {
			return db.CmsRun{}, err
		}
		return db.CmsRun{}, ErrSyncQueued
	}
	if err != nil {
		return db.CmsRun{}, fmt.Errorf("claim sync: %w", err)
	}
	run, err := s.q.CreateCMSRun(ctx, db.CreateCMSRunParams{
		TenantID: tenantID, ConnectionID: connID, Kind: KindSync, TriggeredBy: triggeredBy,
	})
	if err != nil {
		wctx, cancel := closingContext(ctx)
		defer cancel()
		return db.CmsRun{}, errors.Join(fmt.Errorf("record sync: %w", err), s.q.FinishCMSConnectionSync(wctx, db.FinishCMSConnectionSyncParams{
			TenantID: tenantID, ID: connID, LastError: "The sync could not start. Try again later.",
		}))
	}
	res, syncErr := s.sync(ctx, conn)
	// The end of the run is written even when the task's context ran out;
	// the time limit for those writes starts only now.
	wctx, cancel := closingContext(ctx)
	defer cancel()
	run.Status = RunSucceeded
	switch {
	case syncErr != nil:
		run.Status = RunFailed
		run.Error = userMessage(syncErr, "The sync failed. Try again later.")
		logging.Warn(ctx, syncErr, "content connector sync failed", "cms-sync-failed",
			logging.TenantID(tenantID), logging.Provider(extension.Provider(conn.ExtID)))
	case res.projectID == nil:
		run.Status = RunNoChanges
	}
	run.ItemsSeen, run.ItemsChanged, run.ProjectID = int32(res.seen), int32(res.changed), res.projectID
	if run.Skipped, err = json.Marshal(sliceutil.NonNil(res.skipped)); err != nil {
		return run, fmt.Errorf("encode skipped items: %w", err)
	}
	if err := s.q.FinishCMSRun(wctx, db.FinishCMSRunParams{
		TenantID: tenantID, ID: run.ID, Status: run.Status, ItemsSeen: run.ItemsSeen, ItemsChanged: run.ItemsChanged,
		Skipped: run.Skipped, ProjectID: run.ProjectID, Error: run.Error,
	}); err != nil {
		return run, fmt.Errorf("finish sync run: %w", err)
	}
	if err := s.q.FinishCMSConnectionSync(wctx, db.FinishCMSConnectionSyncParams{
		TenantID: tenantID, ID: connID, LastError: run.Error,
	}); err != nil {
		return run, fmt.Errorf("record sync time: %w", err)
	}
	return run, nil
}

func (s *Service) sync(ctx context.Context, conn db.CmsConnection) (res syncResult, err error) {
	actx, userID, err := s.actAs(ctx, conn)
	if err != nil {
		return res, err
	}
	c, err := s.connector(ctx, conn)
	if err != nil {
		return res, err
	}
	items, err := listAll(ctx, c)
	if err != nil {
		return res, err
	}
	res.seen = len(items)
	changed, err := s.changedItems(ctx, conn, items)
	if err != nil {
		return res, err
	}
	res.changed = len(changed)
	if len(changed) == 0 {
		return res, nil
	}
	// A plan with no room for one more byte takes no file: nothing is read
	// from the content system and no project is made.
	if err := planlimit.NewFile(ctx, s.limits, conn.TenantID, 1); err != nil {
		return res, err
	}

	var ready []fetched
	for i, ch := range changed {
		it := ch.Item
		f, err := c.FetchItem(ctx, it.ID, it.Version)
		if err != nil && rateLimited(err) && i > 0 {
			// What was read is taken in; the items not read stay unrecorded,
			// so the next sync reads them, before the items it recorded.
			logging.Warn(ctx, err, "content connector sync stopped by a rate limit", "cms-sync-rate-limited",
				logging.TenantID(conn.TenantID), logging.Provider(extension.Provider(conn.ExtID)))
			reason := userMessage(err, "The content system's rate limit was reached.") + " The next sync takes it in."
			for _, rest := range changed[i:] {
				res.skipped = append(res.skipped, Skipped{Path: rest.Item.Path, Reason: reason})
			}
			res.changed -= len(changed) - i
			break
		}
		if err != nil {
			return res, fmt.Errorf("fetch %s: %w", it.Path, err)
		}
		format, _, err := filterprofile.DetectFormat(ctx, s.q, conn.TenantID, f.Filename, f.Content)
		if err != nil {
			return res, fmt.Errorf("detect format of %s: %w", it.Path, err)
		}
		if format == "" {
			res.skipped = append(res.skipped, Skipped{Path: it.Path, Reason: "This file format is not supported"})
			if err := s.recordItem(ctx, conn, it, nil); err != nil {
				return res, err
			}
			continue
		}
		hash := contentHash(f.Filename, f.Content)
		if !ch.resync && ch.lastHash != nil && *ch.lastHash == hash {
			// A new version with the same content: recorded, not taken in.
			res.changed--
			if err := s.recordItem(ctx, conn, it, ch.lastFileID); err != nil {
				return res, err
			}
			continue
		}
		ready = append(ready, fetched{item: it, filename: f.Filename, content: f.Content, hash: hash})
	}
	if len(ready) == 0 {
		return res, nil
	}
	if conn.TemplateID == nil {
		return res, inputErr("template_id", "The connection's template was deleted. Pick another one.")
	}
	p, err := project.CreateWithTemplate(actx, s.pool, s.q, conn.TenantID, userID, project.CreateParams{
		Name:            fmt.Sprintf("%s · %s", conn.Name, time.Now().UTC().Format("2006-01-02 15:04")),
		SourceLanguage:  conn.SourceLanguage,
		TargetLanguages: conn.TargetLanguages,
		CreatedVia:      project.CreatedViaIntegration,
	}, *conn.TemplateID)
	if err != nil {
		return res, fmt.Errorf("create project: %w", err)
	}
	res.projectID = &p.ID
	ingested := 0
	// Whatever ends the loop, a project that got no file is removed again:
	// no empty project is left behind.
	defer func() {
		if ingested > 0 {
			return
		}
		wctx, cancel := closingContext(ctx)
		defer cancel()
		if _, derr := s.q.MarkProjectDeleted(wctx, db.MarkProjectDeletedParams{ID: p.ID, TenantID: conn.TenantID}); derr != nil {
			err = errors.Join(err, fmt.Errorf("remove the empty project: %w", derr))
			return
		}
		res.projectID = nil
	}()
	for _, f := range ready {
		ing, err := s.files.Ingest(actx, p, f.filename, f.content, file.IngestOptions{RequireText: true})
		if msg, ok := httputil.AsClientError(err); ok {
			res.skipped = append(res.skipped, Skipped{Path: f.item.Path, Reason: msg})
			if err := s.recordItem(ctx, conn, f.item, nil); err != nil {
				return res, err
			}
			continue
		}
		if msg, ok := planlimit.Message(err); ok {
			// A file the plan's storage has no room for stays unrecorded,
			// so the next sync tries it again; smaller files still come in.
			res.skipped = append(res.skipped, Skipped{Path: f.item.Path, Reason: msg})
			res.changed--
			continue
		}
		if err != nil {
			return res, fmt.Errorf("add %s: %w", f.item.Path, err)
		}
		if err := s.recordFile(ctx, conn, p.ID, f.item, ing.File.ID, f.hash); err != nil {
			return res, err
		}
		ingested++
	}
	return res, nil
}

// actAs is ctx carrying the claims of the admin who saved the connection
// last; the project and its files are created in their name. A creator who
// left, lost the role or was disabled stops the sync until another admin
// saves the connection.
func (s *Service) actAs(ctx context.Context, conn db.CmsConnection) (context.Context, int64, error) {
	lost := inputErr("created_by", "The admin who saved this connection is no longer an owner or admin. An owner or admin must save it again.")
	if conn.CreatedBy == nil {
		return ctx, 0, lost
	}
	m, err := s.q.GetMembership(ctx, db.GetMembershipParams{UserID: *conn.CreatedBy, TenantID: conn.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ctx, 0, lost
	}
	if err != nil {
		return ctx, 0, fmt.Errorf("get membership: %w", err)
	}
	if m.DisabledAt.Valid || (m.Role != "owner" && m.Role != "admin") {
		return ctx, 0, lost
	}
	u, err := s.q.GetUser(ctx, m.UserID)
	if err != nil {
		return ctx, 0, fmt.Errorf("get user: %w", err)
	}
	ctx = auth.WithClaims(ctx, &auth.Claims{TenantID: conn.TenantID, UserID: m.UserID, Role: m.Role})
	return auth.WithUserEmail(ctx, u.Email), m.UserID, nil
}

// errConnectorMissing means the connection's connector is not installed: a
// sync fails with it, a delivery waits for the connector to be uploaded again.
var errConnectorMissing = inputErr("ext_id", "The integration is not added. Add it again on Integrations.")

// connector binds the connection's extension to its token and config.
func (s *Service) connector(ctx context.Context, conn db.CmsConnection) (*extension.Connector, error) {
	var token string
	var tokens extension.TokenSource
	if conn.AuthKind == authSignIn {
		// token_encrypted is the refresh token: it never goes to a call.
		inst, err := s.ext.Get(ctx, conn.TenantID, conn.ExtID)
		if errors.Is(err, extension.ErrNotInstalled) {
			return nil, errConnectorMissing
		}
		if err != nil {
			return nil, err
		}
		if conn.SignInLostAt.Valid {
			return nil, inputErr("", msgSignInLost)
		}
		if tokens, err = s.tokensFor(conn, inst); err != nil {
			return nil, err
		}
	} else {
		var err error
		if token, err = s.decrypt(conn); err != nil {
			return nil, err
		}
	}
	license, err := s.decryptLicense(conn)
	if err != nil {
		return nil, err
	}
	var config map[string]string
	if err := json.Unmarshal(conn.Config, &config); err != nil {
		return nil, fmt.Errorf("decode config of connection %d: %w", conn.ID, err)
	}
	c, err := s.ext.Connector(ctx, conn.TenantID, extension.ConnectorParams{
		ExtID: conn.ExtID, Secrets: extension.Secrets{Token: token, LicenseKey: license}, BaseURL: conn.BaseUrl, SourceLang: conn.SourceLanguage, Config: config,
		Tokens: tokens,
	})
	if errors.Is(err, extension.ErrNotInstalled) || errors.Is(err, extension.ErrNotConnector) {
		return nil, errConnectorMissing
	}
	return c, err
}

func listAll(ctx context.Context, c *extension.Connector) ([]extsdk.Item, error) {
	var items []extsdk.Item
	cursor := ""
	for page := 0; ; page++ {
		if page == maxListPages {
			return nil, inputErr("config", fmt.Sprintf("The connector listed more than %d pages. Change the settings to take in fewer.", maxListPages))
		}
		resp, err := c.ListItems(ctx, cursor)
		if err != nil {
			return nil, fmt.Errorf("list items: %w", err)
		}
		items = append(items, resp.Items...)
		if len(items) > maxItemsListed {
			return nil, inputErr("config", fmt.Sprintf("More than %d items match. Change the settings to take in fewer.", maxItemsListed))
		}
		if resp.NextCursor == "" || resp.NextCursor == cursor {
			return items, nil
		}
		cursor = resp.NextCursor
	}
}

// changedItems are the listed items whose version differs from the last one
// taken in, capped at maxChangedPerSync: the items recorded longest ago
// first (never recorded before all), then by path, so a sync a rate limit
// stops partway leaves the read ones last next time. An item marked
// by Sync all files again (MarkCMSItemsForResync) counts as changed.
func (s *Service) changedItems(ctx context.Context, conn db.CmsConnection, items []extsdk.Item) ([]changedItem, error) {
	rows, err := s.q.ListCMSItemVersions(ctx, db.ListCMSItemVersionsParams{TenantID: conn.TenantID, ConnectionID: conn.ID})
	if err != nil {
		return nil, fmt.Errorf("list item versions: %w", err)
	}
	known := make(map[string]db.ListCMSItemVersionsRow, len(rows))
	for _, k := range rows {
		known[k.ExternalID] = k
	}
	seen := map[string]bool{}
	var changed []changedItem
	for _, it := range items {
		if it.ID == "" || seen[it.ID] {
			continue
		}
		seen[it.ID] = true
		k, ok := known[it.ID]
		if ok && !k.Resync && k.Version == it.Version {
			continue
		}
		ch := changedItem{Item: it, resync: k.Resync}
		if ok && k.SyncedAt.Valid {
			ch.syncedAt = k.SyncedAt.Time
		}
		if ok && k.LastContentHash != nil {
			ch.lastFileID, ch.lastHash = k.FileID, k.LastContentHash
		}
		changed = append(changed, ch)
	}
	sort.SliceStable(changed, func(i, j int) bool {
		if !changed[i].syncedAt.Equal(changed[j].syncedAt) {
			return changed[i].syncedAt.Before(changed[j].syncedAt)
		}
		return changed[i].Path < changed[j].Path
	})
	if len(changed) > maxChangedPerSync {
		changed = changed[:maxChangedPerSync]
	}
	return changed, nil
}

func (s *Service) recordItem(ctx context.Context, conn db.CmsConnection, it extsdk.Item, fileID *int64) error {
	if err := s.q.UpsertCMSItem(ctx, db.UpsertCMSItemParams{
		TenantID: conn.TenantID, ConnectionID: conn.ID, ExternalID: it.ID, Path: it.Path, Version: it.Version, FileID: fileID,
	}); err != nil {
		return fmt.Errorf("record item %s: %w", it.Path, err)
	}
	return nil
}

// recordFile links a new file to its item and records the item's version,
// in one transaction, even when the task's context ran out. When that fails
// the file is removed again: a file with no link would never be delivered,
// and the item, still unrecorded, comes back with the next sync.
func (s *Service) recordFile(ctx context.Context, conn db.CmsConnection, projectID int64, it extsdk.Item, fileID int64, hash string) error {
	wctx, cancel := closingContext(ctx)
	defer cancel()
	err := database.InTx(wctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		if err := q.CreateCMSFile(wctx, db.CreateCMSFileParams{
			FileID: fileID, TenantID: conn.TenantID, ConnectionID: conn.ID, ProjectID: projectID,
			ExternalID: it.ID, Path: it.Path, Version: it.Version, ContentHash: &hash,
		}); err != nil {
			return fmt.Errorf("link file %d: %w", fileID, err)
		}
		if err := q.UpsertCMSItem(wctx, db.UpsertCMSItemParams{
			TenantID: conn.TenantID, ConnectionID: conn.ID, ExternalID: it.ID, Path: it.Path, Version: it.Version, FileID: &fileID,
		}); err != nil {
			return err
		}
		return q.InsertCMSDeliveriesForFile(wctx, db.InsertCMSDeliveriesForFileParams{TenantID: conn.TenantID, FileID: fileID})
	})
	if err == nil {
		return nil
	}
	if derr := s.q.DeleteFileTenant(wctx, db.DeleteFileTenantParams{ID: fileID, TenantID: conn.TenantID}); derr != nil {
		err = errors.Join(err, fmt.Errorf("remove unlinked file %d: %w", fileID, derr))
	}
	return err
}

// rateLimited is a connector call the vendor refused for its rate limit.
func rateLimited(err error) bool {
	var ce *extension.CallError
	return errors.As(err, &ce) && ce.Kind == extsdk.ErrorRateLimit
}

// userMessage is the text users see for a failed run: the admin's own
// mistake or the connector's (redacted) message as is, anything else as
// fallback.
func userMessage(err error, fallback string) string {
	var ie *InputError
	if errors.As(err, &ie) {
		return ie.Msg
	}
	var ce *extension.CallError
	if errors.As(err, &ce) {
		return sentence(ce.Msg)
	}
	if msg, ok := extension.Refusal(err); ok {
		return msg
	}
	if msg, ok := httputil.AsClientError(err); ok {
		return msg
	}
	if msg, ok := planlimit.Message(err); ok {
		return msg
	}
	return fallback
}

// sentence makes a connector's message a sentence users can read: trimmed,
// a capital first letter and a final full stop.
func sentence(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return msg
	}
	r, size := utf8.DecodeRuneInString(msg)
	msg = string(unicode.ToUpper(r)) + msg[size:]
	if !strings.HasSuffix(msg, ".") && !strings.HasSuffix(msg, "!") && !strings.HasSuffix(msg, "?") {
		msg += "."
	}
	return msg
}

// connectorSays is a connector's message, named after the connector unless
// the message already starts with its name.
func connectorSays(name, msg string) string {
	msg = sentence(msg)
	if strings.HasPrefix(msg, name) {
		return msg
	}
	return name + ": " + msg
}

// contentHash identifies what an item was taken in as: its file name and
// content.
func contentHash(filename string, content []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%d:%s", len(filename), filename)
	h.Write(content)
	return hex.EncodeToString(h.Sum(nil))
}
