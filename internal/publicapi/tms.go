package publicapi

import (
	"errors"
	"net/http"
	"strings"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/internal/sliceutil"
	"openloc/internal/translationmemory"
)

// TM is a v1 translation memory.
type TM struct {
	ID              int64    `json:"id"`
	Name            string   `json:"name"`
	SourceLanguage  *string  `json:"source_language"`
	TargetLanguages []string `json:"target_languages"`
	EntryCount      int64    `json:"entry_count"`
	CreatedAt       string   `json:"created_at"`
	UpdatedAt       string   `json:"updated_at"`
}

func tmDTO(c db.TmCollection, entries int64) TM {
	targets := c.TargetLanguages
	if targets == nil {
		targets = []string{}
	}
	return TM{ID: c.ID, Name: c.Name, SourceLanguage: c.SourceLanguage, TargetLanguages: targets,
		EntryCount: entries, CreatedAt: timestamp(c.CreatedAt), UpdatedAt: timestamp(c.UpdatedAt)}
}

// TMEntry is one translation unit. updated_by is the label of its last editor.
// score is set on a search: how close the source is to the query, from 0 to 1.
type TMEntry struct {
	ID             int64  `json:"id"`
	SourceLanguage string `json:"source_language"`
	TargetLanguage string `json:"target_language"`
	SourceText     string `json:"source_text"`
	TargetText     string `json:"target_text"`
	// CreatedBy and UpdatedBy are who created the entry and who changed it
	// last; "" when no person is recorded.
	CreatedBy string   `json:"created_by"`
	UpdatedBy string   `json:"updated_by"`
	Score     *float64 `json:"score,omitempty"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
	// Status is confirmed (shared with every project) or pending (confirmed
	// in a project that is not finished, offered only inside it).
	Status string `json:"status"`
	// ProjectID is the project that wrote the entry last; null for imports.
	ProjectID *int64 `json:"project_id"`
}

// TMImport is the progress of one TMX or XLIFF import.
type TMImport struct {
	ID         int64  `json:"id"`
	FileName   string `json:"file_name"`
	Status     string `json:"status"`
	TotalUnits int32  `json:"total_units"`
	Imported   int32  `json:"imported"`
	Skipped    int32  `json:"skipped"`
	// OnConflict is what the import did with a unit whose source the TM held
	// with another target: newest, existing, both or review.
	OnConflict   string            `json:"on_conflict"`
	Breakdown    TMImportBreakdown `json:"breakdown"`
	ErrorMessage *string           `json:"error_message"`
	CreatedAt    string            `json:"created_at"`
	UpdatedAt    string            `json:"updated_at"`
}

// TMImportBreakdown splits an import's skipped units by reason, counts the
// imported units that met a conflict, and counts the imported units in a
// language pair the TM does not declare.
type TMImportBreakdown struct {
	Overwritten          int32            `json:"overwritten"`
	KeptBoth             int32            `json:"kept_both"`
	KeptExisting         int32            `json:"kept_existing"`
	HeldForReview        int32            `json:"held_for_review"`
	DuplicateInTM        int32            `json:"duplicate_in_tm"`
	DuplicateInFile      int32            `json:"duplicate_in_file"`
	NotConfirmed         int32            `json:"not_confirmed"`
	NotConfirmedStatuses map[string]int32 `json:"not_confirmed_statuses"`
	Locked               int32            `json:"locked"`
	NoTranslation        int32            `json:"no_translation"`
	NoSource             int32            `json:"no_source"`
	Unreadable           int32            `json:"unreadable"`
	Failed               int32            `json:"failed"`
	FailedUnitIDs        []string         `json:"failed_unit_ids"`
	OtherLanguagePairs   map[string]int32 `json:"other_language_pairs"`
}

func tmImportDTO(i db.TmImport) TMImport {
	b := translationmemory.ParseImportBreakdown(i.Breakdown)
	return TMImport{ID: i.ID, FileName: i.FileName, Status: i.Status, TotalUnits: i.TotalUnits, Imported: i.Imported,
		Skipped: i.Skipped, OnConflict: i.OnConflict, ErrorMessage: i.ErrorMessage, CreatedAt: timestamp(i.CreatedAt), UpdatedAt: timestamp(i.UpdatedAt),
		Breakdown: TMImportBreakdown{
			Overwritten: b.Overwritten, KeptBoth: b.KeptBoth, KeptExisting: b.KeptExisting, HeldForReview: b.HeldForReview,
			DuplicateInTM: b.DuplicateInTM, DuplicateInFile: b.DuplicateInFile,
			NotConfirmed: b.NotConfirmed, NotConfirmedStatuses: nonNilCounts(b.NotConfirmedStatuses),
			Locked: b.Locked, NoTranslation: b.NoTranslation, NoSource: b.NoSource, Unreadable: b.Unreadable,
			Failed: b.Failed, FailedUnitIDs: sliceutil.NonNil(b.FailedUnitIDs),
			OtherLanguagePairs: nonNilCounts(b.OtherLanguagePairs),
		}}
}

// nonNilCounts is m, or an empty map when it is nil, so the field is an
// object in JSON.
func nonNilCounts(m map[string]int32) map[string]int32 {
	if m == nil {
		return map[string]int32{}
	}
	return m
}

// writeTMError maps a translation memory service error.
func writeTMError(w http.ResponseWriter, err error, verb string) {
	var verr translationmemory.ValidationError
	if errors.As(err, &verr) {
		httputil.BadRequest(w, verr.Msg)
		return
	}
	var inUse translationmemory.InUseError
	if errors.As(err, &inUse) {
		httputil.ErrorCode(w, http.StatusConflict, "in_use", inUse.Error())
		return
	}
	httputil.ServiceError(w, err, verb, "TM")
}

func (h Handlers) listTMs(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Queries.ListTMCollections(r.Context(), auth.TenantIDFromContext(r.Context()))
	if err != nil {
		httputil.ServerError(w, "list", "TMs")
		return
	}
	writeAll(w, rows, func(c db.ListTMCollectionsRow) TM {
		return tmDTO(db.TmCollection{ID: c.ID, Name: c.Name, SourceLanguage: c.SourceLanguage, TargetLanguages: c.TargetLanguages,
			CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}, c.EntryCount)
	})
}

func (h Handlers) createTM(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name            string   `json:"name"`
		SourceLanguage  string   `json:"source_language"`
		TargetLanguages []string `json:"target_languages"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	tm, err := h.TMs.CreateCollection(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), translationmemory.CreateCollectionInput{
		Name: req.Name, SourceLanguage: req.SourceLanguage, TargetLanguages: req.TargetLanguages,
	})
	if err != nil {
		writeTMError(w, err, "create")
		return
	}
	httputil.Created(w, tmDTO(tm, 0))
}

// tmFromRoute loads the {tmID} TM of the caller's tenant.
func (h Handlers) tmFromRoute(w http.ResponseWriter, r *http.Request) (db.TmCollection, bool) {
	id, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return db.TmCollection{}, false
	}
	tm, err := h.Queries.GetTMCollection(r.Context(), db.GetTMCollectionParams{ID: id, TenantID: auth.TenantIDFromContext(r.Context())})
	if httputil.DBError(w, err, "TM") {
		return db.TmCollection{}, false
	}
	return tm, true
}

func (h Handlers) getTM(w http.ResponseWriter, r *http.Request) {
	tm, ok := h.tmFromRoute(w, r)
	if !ok {
		return
	}
	n, err := h.Queries.CountTMEntries(r.Context(), db.CountTMEntriesParams{TmID: tm.ID, Status: translationmemory.ConfirmedOnly})
	if err != nil {
		httputil.ServerError(w, "count", "TM entries")
		return
	}
	httputil.Data(w, tmDTO(tm, n))
}

func (h Handlers) renameTM(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "tmID")
	if err != nil {
		httputil.BadRequest(w, "invalid TM ID")
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := httputil.Decode(r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		httputil.FieldError(w, http.StatusBadRequest, "name", "name is required")
		return
	}
	_, err = h.Queries.RenameTMCollection(r.Context(), db.RenameTMCollectionParams{
		ID: id, Name: strings.TrimSpace(req.Name), TenantID: auth.TenantIDFromContext(r.Context()),
	})
	if httputil.DBError(w, err, "TM") {
		return
	}
	h.getTM(w, r)
}

func (h Handlers) listTMEntries(w http.ResponseWriter, r *http.Request) {
	tm, ok := h.tmFromRoute(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	page := httputil.ParseCursor(r, listMaxLimit)
	status, err := translationmemory.ParseEntryStatus(q.Get("status"))
	if err != nil {
		httputil.FieldError(w, http.StatusBadRequest, "status", err.Error())
		return
	}
	res, err := h.TMs.ListEntries(r.Context(), tm.ID, translationmemory.EntryFilter{
		Status:         status,
		SourceLanguage: langcode.Normalize(q.Get("source_language")),
		TargetLanguage: langcode.Normalize(q.Get("target_language")),
		UpdatedBy:      q.Get("updated_by"),
		Query:          strings.TrimSpace(q.Get("q")),
		Cursor:         page.Cursor,
		Limit:          page.Limit + 1, // +1 to detect has_more
		SkipTotal:      true,
	})
	if err != nil {
		writeTMError(w, err, "list")
		return
	}
	if res.Matches != nil {
		writePage(w, res.Matches, page.Limit, func(e db.SearchTMEntriesCursorRow) int64 { return e.ID }, func(e db.SearchTMEntriesCursorRow) TMEntry {
			out := TMEntry{ID: e.ID, SourceLanguage: e.SourceLanguage, TargetLanguage: e.TargetLanguage, SourceText: e.SourceText,
				TargetText: e.TargetText, CreatedBy: e.CreatedBy, UpdatedBy: e.UpdatedBy, CreatedAt: timestamp(e.CreatedAt), UpdatedAt: timestamp(e.UpdatedAt),
				Status: string(e.Status), ProjectID: e.ProjectID}
			switch s := e.Score.(type) {
			case float64:
				out.Score = &s
			case float32:
				f := float64(s)
				out.Score = &f
			}
			return out
		})
		return
	}
	writePage(w, res.Entries, page.Limit, func(r db.ListTMEntriesCursorRow) int64 { return r.TranslationMemory.ID }, func(r db.ListTMEntriesCursorRow) TMEntry {
		e := r.TranslationMemory
		return TMEntry{ID: e.ID, SourceLanguage: e.SourceLanguage, TargetLanguage: e.TargetLanguage, SourceText: e.SourceText,
			TargetText: e.TargetText, CreatedBy: e.CreatedBy, UpdatedBy: e.UpdatedBy, CreatedAt: timestamp(e.CreatedAt), UpdatedAt: timestamp(e.UpdatedAt),
			Status: string(e.Status), ProjectID: e.ProjectID}
	})
}

func (h Handlers) importTMX(w http.ResponseWriter, r *http.Request) {
	imp, ok := h.TMs.Import(w, r)
	if !ok {
		return
	}
	httputil.JSON(w, http.StatusAccepted, map[string]any{"data": tmImportDTO(imp)})
}

func (h Handlers) listTMImports(w http.ResponseWriter, r *http.Request) {
	tm, ok := h.tmFromRoute(w, r)
	if !ok {
		return
	}
	rows, err := h.Queries.ListTMImports(r.Context(), tm.ID)
	if err != nil {
		httputil.ServerError(w, "list", "imports")
		return
	}
	writeAll(w, rows, tmImportDTO)
}
