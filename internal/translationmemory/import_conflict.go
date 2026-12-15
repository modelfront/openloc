package translationmemory

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/tmx"
)

// OnConflict is what an import does with a conflict: a unit whose languages,
// source text and source tags a confirmed entry of the TM, or an earlier unit
// of the file, holds with another target.
type OnConflict string

const (
	// ConflictNewest keeps the newer translation: the unit's change date (or
	// creation date) against the entry's last change. A newer or equally old
	// unit, or one without a usable date, overwrites the entry; an older one
	// leaves it.
	ConflictNewest OnConflict = "newest"
	// ConflictExisting keeps the entry and leaves the unit out.
	ConflictExisting OnConflict = "existing"
	// ConflictBoth adds the unit as another entry beside the one it meets.
	ConflictBoth OnConflict = "both"
	// ConflictReview holds the unit until a person decides
	// (tm_import_conflicts).
	ConflictReview OnConflict = "review"
)

// ParseOnConflict reads the `on_conflict` field of an import; "" is
// ConflictNewest.
func ParseOnConflict(s string) (OnConflict, error) {
	switch c := OnConflict(s); c {
	case "":
		return ConflictNewest, nil
	case ConflictNewest, ConflictExisting, ConflictBoth, ConflictReview:
		return c, nil
	}
	return "", invalid("on_conflict must be %q, %q, %q or %q", ConflictNewest, ConflictExisting, ConflictBoth, ConflictReview)
}

// History change reasons of an import's overwrite.
const (
	// changeReasonImport: an import with OnConflict newest overwrote the
	// entry.
	changeReasonImport = "import"
	// changeReasonImportReview: a person took a held unit in place of the
	// entry.
	changeReasonImportReview = "import_review"
)

// maxSameSourceRows is how many entries one conflict check reads per source,
// newest first. A variable so a test can lower it.
var maxSameSourceRows int32 = 50

// sourceKey is what makes two units conflict: the languages, the source text
// and its tags as tmx.TagForm.
type sourceKey struct{ sourceLang, targetLang, source, sourceTags string }

func (u importUnit) sourceKey() sourceKey {
	return sourceKey{u.SourceLang, u.TargetLang, u.SourceText, tmx.TagForm(u.SourceRichText)}
}

// conflictRounds splits units so no round holds two units with one source:
// the n-th unit of a source goes in round n. A round is written before the
// next one is checked, so a later unit of the file meets what an earlier one
// left in the TM. File order holds within each source.
func conflictRounds(units []importUnit) [][]importUnit {
	seen := make(map[sourceKey]int, len(units))
	var rounds [][]importUnit
	for _, u := range units {
		k := u.sourceKey()
		n := seen[k]
		seen[k] = n + 1
		if n == len(rounds) {
			rounds = append(rounds, nil)
		}
		rounds[n] = append(rounds[n], u)
	}
	return rounds
}

// conflictEntry is the newest confirmed entry that holds a unit's source.
type conflictEntry struct {
	id        int64
	target    string
	tags      tagKey
	updatedAt time.Time
}

// newestEntries finds, for each unit, the TM's newest confirmed entry with
// the unit's languages, source text and source tags; a unit without one is
// not in the map. cut reports a source whose entries were read only in part.
func newestEntries(ctx context.Context, q db.Querier, tenantID, tmID int64, units []importUnit) (found map[sourceKey]conflictEntry, cut bool, err error) {
	p := db.FindSameSourceTMEntriesParams{TenantID: tenantID, TmID: tmID, PerSource: maxSameSourceRows}
	type text struct{ sourceLang, targetLang, source string }
	ords := make(map[text]int32, len(units))
	for _, u := range units {
		t := text{u.SourceLang, u.TargetLang, u.SourceText}
		if _, ok := ords[t]; ok {
			continue
		}
		p.SourceLanguages = append(p.SourceLanguages, t.sourceLang)
		p.TargetLanguages = append(p.TargetLanguages, t.targetLang)
		p.SourceTexts = append(p.SourceTexts, t.source)
		ords[t] = int32(len(p.SourceTexts))
	}
	rows, err := q.FindSameSourceTMEntries(ctx, p)
	if err != nil {
		return nil, false, fmt.Errorf("find TM entries with the same source: %w", err)
	}
	perOrd := make(map[int32]int32, len(ords))
	byOrd := make(map[int32][]db.FindSameSourceTMEntriesRow, len(ords))
	for _, r := range rows {
		perOrd[r.Ord]++
		byOrd[r.Ord] = append(byOrd[r.Ord], r)
	}
	found = make(map[sourceKey]conflictEntry, len(units))
	for _, u := range units {
		k := u.sourceKey()
		if _, ok := found[k]; ok {
			continue
		}
		ord := ords[text{u.SourceLang, u.TargetLang, u.SourceText}]
		// Rows come newest first: the first with the unit's source tags is the
		// entry the unit meets.
		hit := false
		for _, r := range byOrd[ord] {
			if tmx.TagForm(r.SourceRichText) != k.sourceTags {
				continue
			}
			found[k] = conflictEntry{
				id: r.EntryID, target: r.TargetText,
				tags:      tagsOf(r.SourceRichText, r.TargetRichText),
				updatedAt: r.UpdatedAt.Time,
			}
			hit = true
			break
		}
		if !hit && perOrd[ord] >= maxSameSourceRows {
			cut = true
		}
	}
	return found, cut, nil
}

// same reports whether the entry holds the unit's target, tags included.
func (e conflictEntry) same(u importUnit) bool {
	return e.target == u.TargetText && e.tags == u.key().tags
}

// unitDate is the unit's change date, or its creation date, as the file
// gives it. A unit without one, with one that cannot be read, or with one in
// the future has no date.
func unitDate(u importUnit, now time.Time) (time.Time, bool) {
	for _, s := range []string{u.ChangeDate, u.CreationDate} {
		t := parseTMXDate(s, time.Time{})
		if t.IsZero() || t.After(now) {
			continue
		}
		return t, true
	}
	return time.Time{}, false
}

// newerThan reports whether the unit wins over the entry under
// ConflictNewest: it is newer, as old (to the second, the precision of a TMX
// date), or has no date, so the file wins.
func newerThan(u importUnit, e conflictEntry, now time.Time) bool {
	d, ok := unitDate(u, now)
	if !ok {
		return true
	}
	return !d.Truncate(time.Second).Before(e.updatedAt.Truncate(time.Second))
}

// overwrite is a unit that replaces the target of an entry.
type overwrite struct {
	entryID int64
	unit    importUnit
}

// overwriteEntries gives each entry its unit's target, after a snapshot of
// the entry in its history with reason, in the caller's transaction. The
// entry takes the unit's date, or now when the unit has none or a person
// decides in the review: a decision made now must not look older than a
// file imported later. The entry keeps its creator and takes the unit's
// last editor (unitUsers, with editor for a unit that names nobody); userID
// (0 for none) is who the history records. It returns the
// overwrites whose entry is gone or no longer confirmed: nothing was
// written for them.
func overwriteEntries(ctx context.Context, q *db.Queries, tenantID, tmID, userID int64, editor, reason string, ws []overwrite) ([]overwrite, error) {
	if len(ws) == 0 {
		return nil, nil
	}
	now := time.Now()
	p := db.OverwriteTMEntryTargetsParams{TenantID: tenantID, TmID: tmID}
	for _, w := range ws {
		d, ok := unitDate(w.unit, now)
		if !ok || reason == changeReasonImportReview {
			d = now
		}
		p.Ids = append(p.Ids, w.entryID)
		p.TargetTexts = append(p.TargetTexts, w.unit.TargetText)
		p.TargetRichTexts = append(p.TargetRichTexts, w.unit.TargetRichText)
		p.UpdatedAts = append(p.UpdatedAts, pgtype.Timestamptz{Time: d, Valid: true})
		_, by := unitUsers(w.unit, editor)
		p.UpdatedBys = append(p.UpdatedBys, by)
	}
	if err := q.InsertTMHistoryFromEntries(ctx, db.InsertTMHistoryFromEntriesParams{
		TmID: tmID, Ids: p.Ids, ChangedByUserID: auth.UserIDPtr(userID), ChangeReason: reason,
	}); err != nil {
		return nil, fmt.Errorf("record TM entry history: %w", err)
	}
	changed, err := q.OverwriteTMEntryTargets(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("overwrite TM entries: %w", err)
	}
	done := make(map[int64]bool, len(changed))
	for _, id := range changed {
		done[id] = true
	}
	var gone []overwrite
	for _, w := range ws {
		if !done[w.entryID] {
			gone = append(gone, w)
		}
	}
	return gone, nil
}

// heldUnit is a unit an import holds for review, with the entry it meets.
type heldUnit struct {
	entryID int64
	unit    importUnit
}

// holdUnits records units for review, in the caller's transaction. A unit
// the TM already holds open is not recorded twice.
func holdUnits(ctx context.Context, q *db.Queries, tenantID, tmID, importID int64, hs []heldUnit) error {
	if len(hs) == 0 {
		return nil
	}
	p := db.InsertTMImportConflictsParams{TenantID: tenantID, TmID: tmID, ImportID: importID}
	for _, h := range hs {
		u := h.unit
		p.EntryIds = append(p.EntryIds, h.entryID)
		p.Positions = append(p.Positions, u.pos)
		p.UnitIds = append(p.UnitIds, u.id)
		p.SourceLanguages = append(p.SourceLanguages, u.SourceLang)
		p.TargetLanguages = append(p.TargetLanguages, u.TargetLang)
		p.SourceTexts = append(p.SourceTexts, u.SourceText)
		p.TargetTexts = append(p.TargetTexts, u.TargetText)
		p.SourceRichTexts = append(p.SourceRichTexts, u.SourceRichText)
		p.TargetRichTexts = append(p.TargetRichTexts, u.TargetRichText)
		p.TuIds = append(p.TuIds, u.TUId)
		p.Creators = append(p.Creators, u.Creator)
		p.ChangeUsers = append(p.ChangeUsers, u.ChangeUser)
		p.FileCreatedAts = append(p.FileCreatedAts, fileDate(u.CreationDate))
		p.FileChangedAts = append(p.FileChangedAts, fileDate(u.ChangeDate))
		p.UnitKeys = append(p.UnitKeys, u.key().hash())
	}
	if err := q.InsertTMImportConflicts(ctx, p); err != nil {
		return fmt.Errorf("hold units for review: %w", err)
	}
	return nil
}

// fileDate is a TMX date as stored; NULL when there is none or it cannot be
// read.
func fileDate(s string) pgtype.Timestamptz {
	t := parseTMXDate(s, time.Time{})
	return pgtype.Timestamptz{Time: t, Valid: !t.IsZero()}
}

// hash is the unit key as one string, for tm_import_conflicts.unit_key.
func (k unitKey) hash() string {
	sum := md5.Sum([]byte(strings.Join([]string{
		k.text.sourceLang, k.text.targetLang, k.text.source, k.text.target, k.tags.source, k.tags.target,
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// inImportTx runs fn in one transaction that holds the TM's import lock.
func (s *Service) inImportTx(ctx context.Context, tmID int64, fn func(tx pgx.Tx, q *db.Queries) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.AcquireTMImportLock(ctx, tmID); err != nil {
			return fmt.Errorf("take the TM import lock: %w", err)
		}
		return fn(tx, q)
	})
}
