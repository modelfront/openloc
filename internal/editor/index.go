package editor

import (
	"bytes"
	"context"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/inlinetag"
	"openloc/internal/taskedit"
)

// buildIndex turns the index rows into one array per field and marks
// repetitions: two segments repeat when their source text is identical, in
// the same file or in two files of the scope. sourceLanguage and
// targetLanguage pick the collations the source and target ranks follow.
func buildIndex(rows []db.ListEditorIndexRow, sourceLanguage, targetLanguage string) Index {
	n := len(rows)
	idx := Index{
		SegmentIDs: make([]int64, n), TranslationIDs: make([]int64, n), Positions: make([]int32, n),
		SubPositions: make([]int32, n),
		WordCounts:   make([]int32, n), Statuses: make([]string, n),
		HasTarget: make([]bool, n), StepEdited: make([]bool, n), Predicted: make([]bool, n),
		Origins: make([]string, n), TMMatch: make([]*int16, n), Locked: make([]bool, n),
		InFlight: make([]string, n), ConfirmedVia: make([]string, n), QENoteHeads: make([]string, n),
		HasNotes:   make([]bool, n),
		Repetition: make([]int8, n), JoinsNext: make([]bool, n), JoinsNextParagraph: make([]bool, n), SourceLengths: make([]int32, n),
	}
	first := make(map[string]int, n)
	for i, r := range rows {
		idx.SegmentIDs[i] = r.SegmentID
		idx.Positions[i] = r.Position
		idx.SubPositions[i] = r.SubPosition
		idx.WordCounts[i] = r.WordCount
		idx.TranslationIDs[i] = r.TranslationID
		idx.Statuses[i] = string(r.Status)
		idx.HasTarget[i] = r.HasTarget
		idx.StepEdited[i] = r.StepEdited
		idx.Predicted[i] = r.PredictOutcome.Valid
		if r.Origin.Valid {
			idx.Origins[i] = string(r.Origin.TranslationOrigin)
		}
		idx.TMMatch[i] = r.TmMatchPercent
		idx.Locked[i] = r.Locked
		if r.InFlightPhase.Valid {
			idx.InFlight[i] = string(r.InFlightPhase.TranslationPhase)
		}
		idx.ConfirmedVia[i] = r.ConfirmedVia
		idx.QENoteHeads[i] = r.QeNoteHead
		idx.HasNotes[i] = r.HasNotes
		if r.ViewTaskID != 0 {
			if idx.ViewTasks == nil {
				idx.ViewTasks = make([]int64, n)
			}
			idx.ViewTasks[i] = r.ViewTaskID
		}
		// Counted in UTF-16 code units, as the leverage bar counts characters.
		chars := len(utf16.Encode([]rune(r.SourceText)))
		idx.SourceLengths[i] = int32(chars)

		// A tag-only segment (no source text) repeats nothing: its tags differ.
		if r.SourceText == "" {
			continue
		}
		if j, seen := first[r.SourceText]; seen {
			idx.Repetition[j] = RepetitionSource
			idx.Repetition[i] = RepetitionRepeat
			idx.RepetitionStats.Segments++
			idx.RepetitionStats.Words += len(strings.Fields(r.SourceText))
			idx.RepetitionStats.Characters += chars
		} else {
			first[r.SourceText] = i
		}
	}
	sources := make([]string, n)
	targets := make([]string, n)
	for i, r := range rows {
		sources[i] = r.SourceText
		targets[i] = r.TargetText
	}
	idx.SourceRanks = textRanks(sources, sourceLanguage)
	idx.TargetRanks = textRanks(targets, targetLanguage)
	for i, t := range targets {
		if t == "" {
			idx.TargetRanks[i] = -1
		}
	}
	for i := 0; i+1 < n; i++ {
		if rows[i].FileID != rows[i+1].FileID {
			continue
		}
		within := rows[i].Position == rows[i+1].Position ||
			sameBlock(rows[i].FileFormat, rows[i].UnitKey, rows[i+1].UnitKey)
		idx.JoinsNextParagraph[i] = !within && joinsAcrossBlocks(rows[i].FileFormat)
		idx.JoinsNext[i] = within || idx.JoinsNextParagraph[i]
	}
	return idx
}

// scopeFiles describes each file of the scope: where its rows are in the
// index (rows come file by file, in scope order) and the caller's edit
// refusal, if any, from blocks. A job missing from blocks has no task state
// to refuse on and reads as editable, as taskedit.Guard.Check allows it.
// withPrevious holds the jobs with a finished step round.
func scopeFiles(ctx context.Context, scope Scope, rows []db.ListEditorIndexRow, blocks map[int64]*taskedit.LockedError, withPrevious []int64) []ScopeFile {
	counts := make(map[int64]int, len(scope.Jobs))
	for _, r := range rows {
		counts[r.FileID]++
	}
	out := make([]ScopeFile, len(scope.Jobs))
	first := 0
	for i, j := range scope.Jobs {
		f := ScopeFile{
			JobID: j.JobID, FileID: j.FileID, FileName: j.FileName, FileFormat: string(j.FileFormat),
			InlineHTML: j.InlineHTML, FirstRow: first, RowCount: counts[j.FileID],
			StepName: j.StepName, StepAssignee: visibleAssignee(ctx, j), StepHandedIn: visibleHandIn(ctx, j),
			HasPreviousStep: slices.Contains(withPrevious, j.JobID),
		}
		if j.StepID != 0 {
			f.StepID = &j.StepID
		}
		if j.StepTaskViewID != 0 {
			f.StepTaskViewID = &j.StepTaskViewID
		}
		if b := blocks[j.JobID]; b != nil {
			f.EditBlock = &EditBlock{Code: b.Code, Message: b.Message}
		}
		out[i] = f
		first += f.RowCount
	}
	return out
}

// textRanks gives each text its place in the alphabetical order of the texts
// under the language's collation, from 0; texts that collate equal share a
// rank. An unknown language collates by the root order.
func textRanks(texts []string, lang string) []int32 {
	tag, _ := language.Parse(lang)
	c := collate.New(tag)
	var buf collate.Buffer
	keys := make([][]byte, len(texts))
	order := make([]int, len(texts))
	for i, t := range texts {
		keys[i] = bytes.Clone(c.KeyFromString(&buf, t))
		buf.Reset()
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int { return bytes.Compare(keys[a], keys[b]) })
	ranks := make([]int32, len(texts))
	rank := int32(-1)
	for k, i := range order {
		if k == 0 || !bytes.Equal(keys[i], keys[order[k-1]]) {
			rank++
		}
		ranks[i] = rank
	}
	return ranks
}

// Sentence and range keys: "<block>#<n>" and "<block>#<n>-<m>" where a
// block splits into sentences, "<trans-unit>:<mid>" and
// "<trans-unit>:<mid>~<mid>" for an XLIFF trans-unit's <mrk> sentences.
var (
	numberedSentenceKey = regexp.MustCompile(`^(.*)#\d+(?:-\d+)?$`)
	mrkSentenceKey      = regexp.MustCompile(`^(.*):[^:~]+(?:~[^:~]+)?$`)
)

// sameBlock reports whether two keys look like sentences of one block in a
// format whose sentences a join can put together. It only decides where the
// editor offers a join; the join reads the file itself.
func sameBlock(format db.FileFormat, a, b string) bool {
	var re *regexp.Regexp
	switch format {
	case db.FileFormatTxt, db.FileFormatHtml, db.FileFormatMarkdown, db.FileFormatMdx, db.FileFormatJsonI18n,
		db.FileFormatDocx, db.FileFormatPdf, db.FileFormatXml, db.FileFormatSvg, db.FileFormatFlare, db.FileFormatPptx, db.FileFormatIdml:
		re = numberedSentenceKey
	case db.FileFormatXliff:
		re = mrkSentenceKey
	default:
		return false
	}
	ma, mb := re.FindStringSubmatch(a), re.FindStringSubmatch(b)
	return ma != nil && mb != nil && ma[1] == mb[1]
}

// joinsAcrossBlocks reports a format whose neighbour blocks may join (Word
// paragraphs, PDF text blocks). The editor offers the join on every row; the
// join reads the file and refuses blocks of another style or container.
func joinsAcrossBlocks(format db.FileFormat) bool {
	return format == db.FileFormatDocx || format == db.FileFormatPdf
}

var refKeyRe = regexp.MustCompile(`\bref_key="([^"]*)"`)

var refKeyUnescape = strings.NewReplacer("&quot;", `"`, "&lt;", "<", "&gt;", ">", "&amp;", "&")

// refKeys returns every segment key a cross-reference chip in these tagged
// sources points at, decoded, sorted and without duplicates.
func refKeys(richSources []string) []string {
	seen := map[string]bool{}
	for _, rich := range richSources {
		for _, tag := range inlinetag.Tags(rich) {
			if m := refKeyRe.FindStringSubmatch(tag.Raw); m != nil {
				seen[refKeyUnescape.Replace(m[1])] = true
			}
		}
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
