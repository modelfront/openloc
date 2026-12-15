package parser

import "fmt"

// A crafted deck can name one part many times: a drawing shown by many
// frames, a template shape drawn on every slide, a notes page shared by
// slides. These budgets bound what one preview does in all.

// maxPPTXLayoutRead caps what one preview reads: the elements of every shape
// it visits, the bytes of every text body, and pptxItemCost for every slide,
// text, paragraph, run and table cell it builds. A part drawn again (a
// master shape on every slide, a SmartArt drawing every frame shows) is
// charged again, so a small file cannot multiply the work. A deck past it is
// too large to preview.
var maxPPTXLayoutRead = 64 << 20

// pptxItemCost is what building one value of the deck costs, about the
// memory it takes; an empty paragraph is a few bytes of XML but a whole
// PPTXParagraph.
const pptxItemCost = 128

// maxPPTXLayoutShapes caps the shapes one preview draws.
var maxPPTXLayoutShapes = 200_000

// pptxCheckEvery is how many units the reader spends between two looks at
// the request: a cancelled or timed-out request stops inside a slide too.
const pptxCheckEvery = 1 << 16

// charge spends n units of the read budget; false once reading has halted.
func (r *pptxLayoutReader) charge(n int) bool {
	if r.halt != nil {
		return false
	}
	if r.readLeft < n {
		r.halt = fmt.Errorf("%w: more than %d units to read", ErrPPTXTooLarge, maxPPTXLayoutRead)
		return false
	}
	r.readLeft -= n
	if r.sinceCheck += n; r.sinceCheck >= pptxCheckEvery {
		r.sinceCheck = 0
		if err := r.ctx.Err(); err != nil {
			r.halt = err
			return false
		}
	}
	return true
}

// add appends a drawn shape, charged to the deck's shape budget.
func (sc *pptxSlideCtx) add(out []PPTXShape, s PPTXShape) []PPTXShape {
	if sc.r.halt != nil {
		return out
	}
	if sc.r.shapesLeft <= 0 {
		sc.r.halt = fmt.Errorf("%w: more than %d shapes to draw", ErrPPTXTooLarge, maxPPTXLayoutShapes)
		return out
	}
	sc.r.shapesLeft--
	return append(out, s)
}
