package segmentedit

import (
	"context"
	"errors"
	"fmt"
	"io"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/pipeline"
)

// planSentenceJoin joins sentences of one block, or runs of them a join made
// before, into one row over the whole run. Its source and chips are the run as
// the file's parser numbers it, so export writes its translation over those
// sentences and the text between them. A sentence split in this job joins
// only with all of its pieces. Rows of neighbour blocks join too when the
// format says where its blocks sit (DOCX paragraphs, PDF text blocks) and
// the blocks may be joined: see parser.FileSentences.
func (s *Service) planSentenceJoin(ctx context.Context, job db.Job, tenantID int64, f db.File, rows []row, between []row) (joinPlan, error) {
	p, original, release, err := s.readOriginal(ctx, tenantID, f)
	if err != nil {
		return joinPlan{}, err
	}
	defer release()
	if joiner, ok := p.(parser.BlockJoiner); ok {
		fs, err := joiner.FileSentences(original)
		if err != nil {
			return joinPlan{}, err
		}
		if _, _, ok := fs.Locate(exportKey(rows[0])); ok {
			return planRun(job, f, rows, between, runLocator{locate: fs.Locate, rng: fs.Range, refuse: ErrParagraphsNotJoinable})
		}
	}
	joiner, ok := p.(parser.SentenceJoiner)
	if !ok {
		return joinPlan{}, ErrOtherUnit
	}
	blocks, err := joiner.SentenceBlocks(original)
	if err != nil {
		return joinPlan{}, err
	}
	block := -1
	return planRun(job, f, rows, between, runLocator{
		locate: func(key string) (int, int, bool) {
			b, i, j, ok := locate(blocks, key)
			if !ok || (block >= 0 && b != block) {
				return 0, 0, false
			}
			block = b
			return i, j, true
		},
		rng:    func(i, j int) (parser.SentenceRange, error) { return blocks[block].Range(i, j) },
		refuse: ErrOtherUnit,
	})
}

// runLocator finds the sentences a row's key names and joins runs of them.
type runLocator struct {
	locate func(key string) (i, j int, ok bool)
	rng    func(i, j int) (parser.SentenceRange, error)
	// refuse is the answer for rows the format will not join.
	refuse error
}

// planRun joins the rows' runs of sentences into one, as loc numbers them.
func planRun(job db.Job, f db.File, rows []row, between []row, loc runLocator) (joinPlan, error) {
	runs := make(map[int64][2]int, len(rows))
	var order [][2]int
	for _, r := range rows {
		i, j, ok := loc.locate(exportKey(r))
		if !ok {
			return joinPlan{}, ErrOtherUnit
		}
		run := [2]int{i, j}
		runs[r.TranslationID] = run
		if len(order) == 0 || order[len(order)-1] != run {
			if len(order) > 0 && run[0] != order[len(order)-1][1]+1 {
				return joinPlan{}, ErrNotAdjacent
			}
			order = append(order, run)
		}
	}
	if len(order) < 2 {
		return joinPlan{}, ErrOtherUnit
	}
	picked := make(map[int64]bool, len(rows))
	touched := map[string]bool{}
	for _, r := range rows {
		picked[r.TranslationID] = true
		touched[exportKey(r)] = true
	}
	for _, b := range between {
		if touched[exportKey(b)] && !picked[b.TranslationID] {
			return joinPlan{}, ErrJoinPartial
		}
	}

	first, last := order[0][0], order[len(order)-1][1]
	rng, err := loc.rng(first, last)
	switch {
	case errors.Is(err, parser.ErrSentenceRange):
		return joinPlan{}, ErrJoinUnsafe
	case errors.Is(err, parser.ErrBlockBoundary):
		return joinPlan{}, loc.refuse
	case err != nil:
		return joinPlan{}, err
	}
	// A row's chips are numbered within its own run; the joined run numbers
	// them from its first sentence's offset.
	shift := make(map[[2]int]int, len(order))
	for _, run := range order {
		off := rng.Offsets[run[0]-first]
		if run[0] != run[1] {
			old, err := loc.rng(run[0], run[1])
			if err != nil {
				return joinPlan{}, err
			}
			off -= old.Offsets[0]
		}
		shift[run] = off
	}
	plan := joinPlan{segment: languageSegment(job, f, rows[0], rng.Key, parser.Piece{Text: rng.Text, Rich: rng.Rich})}
	plan.targetText, plan.targetRich = joinTargets(rows, func(r row) int {
		return int(r.ChipBase) + shift[runs[r.TranslationID]]
	})
	return plan, nil
}

// readOriginal reads the job's file f, of tenantID, with the parser export
// uses. release frees the parse slot it holds.
func (s *Service) readOriginal(ctx context.Context, tenantID int64, f db.File) (parser.Parser, []byte, func(), error) {
	opts, err := parser.FileOptions(pipeline.StoredFile(f))
	if err != nil {
		return nil, nil, nil, err
	}
	p, err := parser.GetParserWith(string(f.Format), opts)
	if err != nil {
		return nil, nil, nil, err
	}
	if _, ok := p.(parser.SentenceJoiner); !ok {
		return nil, nil, nil, ErrOtherUnit
	}
	if s.storage == nil {
		return nil, nil, nil, fmt.Errorf("file storage is not configured")
	}
	body, err := s.storage.Download(ctx, f.StoragePath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("download original: %w", err)
	}
	defer body.Close()
	original, err := io.ReadAll(body)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read original: %w", err)
	}
	release, err := parser.Admit(ctx, p, len(original), tenantID)
	if err != nil {
		return nil, nil, nil, err
	}
	return p, original, release, nil
}

// locate finds the block and the sentences a sentence or range key names.
func locate(blocks []parser.SentenceBlock, key string) (block, i, j int, ok bool) {
	for b, blk := range blocks {
		if i, j, ok := blk.Locate(key); ok {
			return b, i, j, true
		}
	}
	return 0, 0, 0, false
}
