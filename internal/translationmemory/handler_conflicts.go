package translationmemory

import (
	"cmp"
	"encoding/csv"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/ptr"
	"openloc/internal/tmx"
)

// The conflicts an import held for review (OnConflict review), for managers
// and above: the gates of the TM's import routes (RequireManager,
// RequireTMOwnership).

// ImportConflict is a held unit beside the entry it conflicts with.
type ImportConflict struct {
	ID int64 `json:"id"`
	// ImportID and FileName name the import that held it; null and "" once
	// that import is gone.
	ImportID       *int64 `json:"import_id"`
	FileName       string `json:"file_name"`
	Position       int32  `json:"position"`
	UnitID         string `json:"unit_id"`
	SourceLanguage string `json:"source_language"`
	TargetLanguage string `json:"target_language"`
	SourceText     string `json:"source_text"`
	SourceRichText string `json:"source_rich_text"`
	// Existing is the entry as it is now; null when it is gone, and then
	// taking the incoming unit adds it as a new entry.
	Existing *ConflictTarget `json:"existing"`
	Incoming ConflictTarget  `json:"incoming"`
}

// ConflictTarget is one side of a conflict: its target, when it was last
// changed and by whom.
type ConflictTarget struct {
	Text     string `json:"text"`
	RichText string `json:"rich_text"`
	// Date is RFC 3339; null for a unit whose file gives no date.
	Date *string `json:"date"`
	By   string  `json:"by"`
}

func importConflictDTO(r db.ListOpenTMImportConflictsRow) ImportConflict {
	c := ImportConflict{
		ID: r.ID, ImportID: r.ImportID, FileName: r.FileName, Position: r.Position, UnitID: r.UnitID,
		SourceLanguage: r.SourceLanguage, TargetLanguage: r.TargetLanguage,
		SourceText: r.SourceText, SourceRichText: r.SourceRichText,
		Incoming: ConflictTarget{
			Text: r.TargetText, RichText: r.TargetRichText,
			Date: rfc3339(cmpDate(r.FileChangedAt, r.FileCreatedAt)), By: cmp.Or(fileUser(r.ChangeUser), fileUser(r.Creator)),
		},
	}
	if r.EntryID != nil && r.EntryTargetText != nil {
		c.Existing = &ConflictTarget{
			Text: *r.EntryTargetText, RichText: r.EntryTargetRichText,
			Date: rfc3339(r.EntryUpdatedAt), By: r.EntryUpdatedBy,
		}
	}
	return c
}

// cmpDate is the first valid date.
func cmpDate(ts ...pgtype.Timestamptz) pgtype.Timestamptz {
	for _, t := range ts {
		if t.Valid {
			return t
		}
	}
	return pgtype.Timestamptz{}
}

func rfc3339(t pgtype.Timestamptz) *string {
	if !t.Valid {
		return nil
	}
	s := t.Time.UTC().Format(time.RFC3339)
	return &s
}

// HandleListConflicts handles GET /api/tms/{tmID}/conflicts?cursor=&limit=:
// one page of the TM's held conflicts in the order they were held, with the
// number that wait on the first page.
func (h *Handler) HandleListConflicts(w http.ResponseWriter, r *http.Request) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	page := httputil.ParseCursor(r, 200)
	rows, err := h.queries.ListOpenTMImportConflicts(r.Context(), db.ListOpenTMImportConflictsParams{
		TmID: tmID, TenantID: tenantID, AfterID: page.Cursor, PageLimit: page.Limit,
	})
	if err != nil {
		logging.Error(r.Context(), err, "TM conflicts could not be listed", "tm-conflicts-list-failed", logging.TMID(tmID))
		httputil.ServerError(w, "list", "conflicts")
		return
	}
	total := int64(-1)
	if page.Cursor == 0 {
		if total, err = h.queries.CountOpenTMImportConflicts(r.Context(), db.CountOpenTMImportConflictsParams{
			TmID: tmID, TenantID: tenantID,
		}); err != nil {
			logging.Error(r.Context(), err, "TM conflicts could not be counted", "tm-conflicts-count-failed", logging.TMID(tmID))
			httputil.ServerError(w, "count", "conflicts")
			return
		}
	}
	out := make([]ImportConflict, len(rows))
	for i, row := range rows {
		out[i] = importConflictDTO(row)
	}
	var next int64
	if len(rows) > 0 {
		next = rows[len(rows)-1].ID
	}
	httputil.Paginated(w, out, next, len(rows) == int(page.Limit), total)
}

// HandleResolveConflicts handles POST /api/tms/{tmID}/conflicts/resolve with
// {"resolution": "keep_existing"|"take_incoming"|"keep_both", "ids": [...]}
// or {"resolution": ..., "all": true}: the decision for the named conflicts,
// or for the ones that wait. Answers {"resolved": n, "more": bool}: with all,
// one call decides a bounded number, and more says to call again.
func (h *Handler) HandleResolveConflicts(w http.ResponseWriter, r *http.Request) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}
	var req struct {
		Resolution string  `json:"resolution"`
		IDs        []int64 `json:"ids"`
		All        bool    `json:"all"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	res, err := ParseConflictResolution(req.Resolution)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	n, more, err := h.ResolveConflicts(r.Context(), auth.TenantIDFromContext(r.Context()), tmID,
		auth.UserIDFromContext(r.Context()), req.IDs, req.All, res)
	if refusedUpload(w, err) {
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "TM conflicts could not be decided", "tm-conflicts-resolve-failed",
			logging.TMID(tmID), logging.Count(n))
		httputil.ServerError(w, "decide", "conflicts")
		return
	}
	httputil.Data(w, struct {
		Resolved int  `json:"resolved"`
		More     bool `json:"more"`
	}{n, more})
}

// conflictsCSVHeader is the conflict download's columns, in order.
var conflictsCSVHeader = []string{"File", "Position in file", "Unit ID", "Source", "Existing translation",
	"Existing date", "Existing by", "Incoming translation", "Incoming date", "Incoming by"}

// propExistingTarget is the <prop> a conflict download in TMX gives each unit:
// the target of the entry it conflicts with.
const propExistingTarget = "x-existing-target"

// HandleExportConflicts handles GET
// /api/tms/{tmID}/conflicts/export?format=csv|tmx: every held conflict of the
// TM as a download. CSV (the default) shows both targets; TMX holds the
// incoming units, to correct and import again, each with the existing target
// as a <prop>.
func (h *Handler) HandleExportConflicts(w http.ResponseWriter, r *http.Request) {
	tmID, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}
	format, ok := parseImportReportFormat(r.URL.Query().Get("format"))
	if !ok {
		httputil.BadRequest(w, "format must be csv or tmx")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	read := func(after int64) ([]db.ListOpenTMImportConflictsRow, error) {
		return h.queries.ListOpenTMImportConflicts(r.Context(), db.ListOpenTMImportConflictsParams{
			TmID: tmID, TenantID: tenantID, AfterID: after, PageLimit: importReportBatch,
		})
	}
	// The first rows are read before anything is sent, so a list that
	// cannot be read is an error and never an empty download.
	first, err := read(0)
	if err != nil {
		logging.Error(r.Context(), err, "TM conflicts could not be read", "tm-conflicts-export-failed", logging.TMID(tmID))
		httputil.ServerError(w, "read", "conflicts")
		return
	}
	w.Header().Set("Content-Type", format.contentType())
	httputil.SetAttachmentFilename(w, "conflicts to review."+string(format))
	each := func(visit func([]db.ListOpenTMImportConflictsRow) error) error {
		rows := first
		for {
			if err := visit(rows); err != nil {
				return err
			}
			if len(rows) < int(importReportBatch) {
				return nil
			}
			if rows, err = read(rows[len(rows)-1].ID); err != nil {
				return err
			}
		}
	}
	if format == reportTMX {
		err = writeConflictsTMX(w, first, each)
	} else {
		err = writeConflictsCSV(w, each)
	}
	if err != nil {
		// The download has started: the status cannot change any more.
		logging.Error(r.Context(), err, "TM conflicts download failed", "tm-conflicts-download-failed", logging.TMID(tmID))
	}
}

func writeConflictsCSV(w io.Writer, each func(func([]db.ListOpenTMImportConflictsRow) error) error) error {
	if _, err := io.WriteString(w, "\xEF\xBB\xBF"); err != nil {
		return err
	}
	cw := csv.NewWriter(w)
	if err := cw.Write(conflictsCSVHeader); err != nil {
		return err
	}
	err := each(func(rows []db.ListOpenTMImportConflictsRow) error {
		for _, row := range rows {
			c := importConflictDTO(row)
			existing := ConflictTarget{}
			if c.Existing != nil {
				existing = *c.Existing
			}
			line := []string{
				httputil.CSVText(c.FileName), strconv.Itoa(int(c.Position)), httputil.CSVText(c.UnitID),
				httputil.CSVText(c.SourceText),
				httputil.CSVText(existing.Text), ptr.Deref(existing.Date), httputil.CSVText(existing.By),
				httputil.CSVText(c.Incoming.Text), ptr.Deref(c.Incoming.Date), httputil.CSVText(c.Incoming.By),
			}
			if err := cw.Write(line); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	cw.Flush()
	return cw.Error()
}

func writeConflictsTMX(w io.Writer, first []db.ListOpenTMImportConflictsRow, each func(func([]db.ListOpenTMImportConflictsRow) error) error) error {
	srcLang := tmxAnySourceLang
	if len(first) > 0 {
		srcLang = first[0].SourceLanguage
	}
	if err := tmx.WriteHeader(w, srcLang); err != nil {
		return err
	}
	err := each(func(rows []db.ListOpenTMImportConflictsRow) error {
		entries := make([]tmx.Entry, len(rows))
		for i, r := range rows {
			e := tmx.Entry{
				SourceLang: r.SourceLanguage, TargetLang: r.TargetLanguage,
				SourceText: r.SourceText, TargetText: r.TargetText,
				SourceRichText: r.SourceRichText, TargetRichText: r.TargetRichText,
				TUId: r.UnitID, Creator: fileUser(r.Creator), ChangeUser: fileUser(r.ChangeUser),
				CreationDate: formatTMXDate(r.FileCreatedAt), ChangeDate: formatTMXDate(r.FileChangedAt),
			}
			if r.EntryTargetText != nil {
				e.Props = []tmx.Prop{{Type: propExistingTarget, Value: *r.EntryTargetText}}
			}
			entries[i] = e
		}
		return tmx.WriteEntries(w, entries)
	})
	if err != nil {
		return err
	}
	return tmx.WriteFooter(w)
}
