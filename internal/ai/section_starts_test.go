package ai

import (
	"fmt"
	"sync"
	"testing"

	"openloc/internal/segmentprompt"
)

// batchOf is a batch of the given segment ids.
func batchOf(ids ...string) []batchItem {
	b := make([]batchItem, len(ids))
	for i, id := range ids {
		b[i] = batchItem{ID: id}
	}
	return b
}

func allStarted(st *sectionStarts) bool {
	select {
	case <-st.all:
		return true
	default:
		return false
	}
}

// The batch that claims a section's first warm-up is that section's lead,
// whichever batch of the section asked first; a later batch of the same
// section is never the lead, even one that claims a warm-up of its own size.
func TestSectionStarts_TheFirstClaimLeadsItsSection(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, bigDoc(100))
	if d.Sections() != 3 {
		t.Fatalf("sections = %d, want 3", d.Sections())
	}
	// Sections hold ids 0-32, 33-65 and 66-99.
	a, c, small := batchOf("0", "1"), batchOf("2", "3"), batchOf("4")
	other := batchOf("40", "41")
	st := newSectionStarts(d, [][]batchItem{a, c, small, other})

	lead, first, _ := st.claim(d.sectionOfBatch(c), d.warmupFor(c))
	if !lead || !first {
		t.Fatalf("the section's first claim: lead=%v first=%v, want both", lead, first)
	}
	if lead, first, _ := st.claim(d.sectionOfBatch(a), d.warmupFor(a)); lead || first {
		t.Errorf("a same-size batch after it: lead=%v first=%v, want neither", lead, first)
	}
	if lead, first, _ := st.claim(d.sectionOfBatch(small), d.warmupFor(small)); lead || !first {
		t.Errorf("another size in the same section: lead=%v first=%v, want its own warm-up but no lead", lead, first)
	}
	st.started()
	if allStarted(st) {
		t.Fatal("every batch went before section 1's lead had a slot")
	}
	if lead, _, _ := st.claim(d.sectionOfBatch(other), d.warmupFor(other)); !lead {
		t.Fatal("section 1's first claim is not its lead")
	}
	st.started()
	if !allStarted(st) {
		t.Error("both sections' leads hold slots, but the other batches still wait")
	}
}

// A section whose warm-up an earlier call of the same Document already claimed
// has no lead in this call: its first batch counts it as begun at once, so the
// call's other batches never wait for it.
func TestSectionStarts_AWarmUpClaimedEarlierLeadsNothing(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, bigDoc(100))
	b := batchOf("0", "1")
	if first, _ := d.warmupFor(b).claim(); !first {
		t.Fatal("the earlier call's claim")
	}
	st := newSectionStarts(d, [][]batchItem{b})
	if lead, first, ready := st.claim(d.sectionOfBatch(b), d.warmupFor(b)); lead || first || ready == nil {
		t.Errorf("lead=%v first=%v ready=%v, want a wait on the earlier warm-up and no lead", lead, first, ready != nil)
	}
	if !allStarted(st) {
		t.Error("the call waits for a lead it will never have")
	}
}

// Many batches of one section and one size claim at once: whichever gets the
// warm-up is the section's lead, every time. Deciding the lead and claiming
// the warm-up in two steps lets one batch become the opener while another
// takes the warm-up, leaving the section with no lead.
func TestSectionStarts_TheWarmUpsClaimerIsTheLeadUnderRace(t *testing.T) {
	for round := 0; round < 2000; round++ {
		// A fresh Document copy per round: warm-ups are shared by copies.
		doc := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, bigDoc(100))
		batches := [][]batchItem{}
		for i := 0; i < 8; i++ {
			batches = append(batches, batchOf(fmt.Sprint(2*i), fmt.Sprint(2*i+1)))
		}
		st := newSectionStarts(doc, batches)
		var wg sync.WaitGroup
		var mu sync.Mutex
		leads, firsts, leadIsFirst := 0, 0, true
		for _, b := range batches {
			wg.Add(1)
			go func(b []batchItem) {
				defer wg.Done()
				lead, first, _ := st.claim(doc.sectionOfBatch(b), doc.warmupFor(b))
				mu.Lock()
				defer mu.Unlock()
				if lead {
					leads++
				}
				if first {
					firsts++
					leadIsFirst = leadIsFirst && lead
				}
			}(b)
		}
		wg.Wait()
		if leads != 1 || firsts != 1 || !leadIsFirst || allStarted(st) {
			t.Fatalf("round %d: leads=%d firsts=%d claimer is lead=%v all started=%v, want one lead that claimed the warm-up and the others waiting for it",
				round, leads, firsts, leadIsFirst, allStarted(st))
		}
	}
}
