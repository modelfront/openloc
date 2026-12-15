package parser

// reconstructCross is Reconstruct for a file with ranges over blocks. A range
// joins its blocks into one: the first block gets its own sentences before
// the range, the range's translation, then the sentences the range leaves of
// its last block, and every other block it touches is removed. Ranges that
// share a block (the end of A with B, the rest of B with C) make one block of
// all of them. Every other block is written as Reconstruct writes it.
func (s sentenceSegmenter) reconstructCross(original []byte, translations, merged map[string]string, blocks []Segment, plans map[string]sentencePlan, w blockWriter) ([]byte, error) {
	fs := newFileSentences(blocks, plans)
	for k := range translations {
		if _, _, ok := splitCrossRangeKey(k); ok {
			delete(merged, k)
		}
	}
	crosses, err := fs.crossExports(translations)
	if err != nil {
		return nil, err
	}
	startsAt := make(map[int]*crossExport, len(crosses))
	for n := range crosses {
		startsAt[crosses[n].head] = &crosses[n]
	}
	ranges := numberedRanges(translations)
	writer := func(m, chipOffset int) blockWriting {
		blk := fs.blocks[m]
		bw := s.blockWriting(blk.seg, blk.plan, blk.split, translations, merged, ranges[blk.seg.Key])
		bw.chipOffset = chipOffset
		return bw
	}

	joins := make([]BlockJoin, 0, len(crosses))
	// separate fills the piece between a range's translation and the sentences
	// it leaves of its last block, once both are written.
	separate := func(pieces []sentencePiece, at int) {
		if at+1 < len(pieces) {
			pieces[at].text = TargetSeparator(RichPlainText(pieces[at-1].text), RichPlainText(pieces[at+1].text))
		}
	}
	for m := 0; m < len(fs.blocks); m++ {
		blk := fs.blocks[m]
		if startsAt[m] == nil {
			if !blk.split {
				continue // written under its own key, as the inner parser reads it
			}
			if _, whole := translations[blk.seg.Key]; whole {
				continue
			}
			bw := writer(m, 0)
			if pieces, translated := bw.sentences([]sentencePiece{{text: bw.gap(0)}}, 0, len(blk.plan.parts)-1); translated {
				merged[blk.seg.Key] = joinPieces(pieces)
			}
			continue
		}

		// One block from here to the last block of the last range in the chain.
		join := BlockJoin{Into: blk.seg.Key, From: []string{}}
		pieces := []sentencePiece{{text: writer(m, 0).gap(0)}}
		cur, from, offset := m, 0, 0 // the block being written, its first sentence, its chip offset
		var seps []int               // pieces that separate a translation from the rest of its last block
		for {
			bw := writer(cur, offset)
			c := startsAt[cur]
			last := len(fs.blocks[cur].plan.parts) - 1
			if c == nil {
				pieces, _ = bw.sentences(pieces, from, last)
				break
			}
			pieces, _ = bw.sentences(pieces, from, c.from-1)
			t := translations[c.key]
			if s.richExport {
				t = shiftChipIDs(t, c.base+offset)
			}
			pieces = append(pieces, sentencePiece{text: t, translated: true})
			for k := cur + 1; k <= c.tail; k++ {
				offset += fs.blocks[k-1].chips
				key := fs.blocks[k].seg.Key
				join.From = append(join.From, key)
				for i := range fs.blocks[k].plan.parts {
					delete(merged, fs.blocks[k].sentenceKey(i))
				}
				delete(merged, key)
			}
			tailLast := len(fs.blocks[c.tail].plan.parts) - 1
			if c.to == tailLast {
				pieces = append(pieces, sentencePiece{text: writer(c.tail, offset).gap(tailLast + 1)})
				cur = c.tail
				break
			}
			// The rest of the last block follows the range in this block.
			seps = append(seps, len(pieces))
			pieces = append(pieces, sentencePiece{})
			cur, from = c.tail, c.to+1
		}
		for _, at := range seps {
			separate(pieces, at)
		}
		merged[blk.seg.Key] = joinPieces(pieces)
		joins = append(joins, join)
		m = cur
	}
	return w.reconstructBlocks(original, merged, joins)
}
