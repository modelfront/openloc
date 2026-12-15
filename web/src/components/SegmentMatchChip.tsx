import { Chip, type ChipColor, type ChipFill } from '@/components/ui/chip'
import { TM_ENTRY_PRESETS } from '@/components/ui/chip-presets'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import type { MatchChip } from '../lib/segment-status'
import { tmMatchChipInfo } from './SegmentRow.shared'

const REPETITION_SOURCE_TITLE = 'Source of repetitions — confirming this auto-propagates to identical-source segments'
const REPETITION_TITLE = 'Repetition — the same source appears in an earlier segment'

interface ChipSpec {
  label: string
  tip: string
  color?: ChipColor
  fill?: ChipFill
  bold?: boolean
  testId?: string
  /** The TM fill took placeables or terms from this segment. */
  adapted?: boolean
}

/**
 * The Match column's ONE provenance chip — deriveMatchChip picks it with
 * priority repetition > TM% > APE > MT > File (mutually exclusive by design).
 * A repetition source from TM keeps its percentage and adds the arrow: 98%→.
 * A later repetition from TM shows its percentage after the dashed arrow:
 * ⇢98%.
 *
 * Provenance is grey; only the TM percentage carries a colour, because only
 * it says something about quality. Otherwise this column would light up on
 * every row and stop meaning anything.
 *
 * The two repetition chips are told apart by their arrow glyph (→R solid =
 * source, ⇢R dashed = derived), not by colour. A dashed outline is not
 * available: Chip's edge is a ring, and rings are box-shadows, which CSS
 * cannot dash.
 */
function chipSpec(chip: MatchChip, tmPercent: number | null | undefined, originEdited: boolean, placeablesReplaced: number): ChipSpec {
  const tm = tmMatchChipInfo(tmPercent, originEdited)
  // The row's own TM fill took the segment's placeables or terms.
  const adapted = placeablesReplaced > 0
  const tmTip = adapted ? `${tm.title}. ${TM_ENTRY_PRESETS.placeables.title}` : tm.title
  // The placeables hint ends its own sentence; the TM title does not.
  const sourceTip = `${tmTip}${adapted ? '' : '.'} ${REPETITION_SOURCE_TITLE}`
  switch (chip) {
    case 'tm_repetition_source':
      return { label: `${tm.label}→`, tip: sourceTip, color: tm.color, fill: tm.fill, testId: 'repetition-source-badge', adapted }
    case 'repetition_source':
      return { label: '→R', tip: REPETITION_SOURCE_TITLE, bold: true, testId: 'repetition-source-badge' }
    case 'tm_repetition':
      return { label: `⇢${tm.label}`, tip: `${tmTip}${adapted ? '' : '.'} ${REPETITION_TITLE}`, color: tm.color, fill: tm.fill, testId: 'repetition-badge', adapted }
    case 'repetition':
      return { label: '⇢R', tip: REPETITION_TITLE, bold: true, testId: 'repetition-badge' }
    case 'tm':
      return { label: tm.label, tip: tmTip, color: tm.color, fill: tm.fill, adapted }
    case 'ape':
      return { label: 'APE', tip: 'Machine translated, post-edited by APE' }
    case 'mt':
      return { label: 'MT', tip: originEdited ? 'Machine translated, edited since' : 'Machine translated', fill: originEdited ? 'outline' : 'solid' }
    case 'file':
      return { label: 'File', tip: 'Imported from bilingual file' }
  }
}

/** The chip, with its meaning in a tooltip that opens at once on hover or
 *  keyboard focus. The chip is the trigger and carries the same text as its
 *  accessible name: Base UI's tooltip adds no aria-describedby. A mouse press
 *  takes no focus: on a read-only row the grid's arrow keys and Tab move
 *  between segments only while nothing has focus. */
export default function SegmentMatchChip({ chip, tmPercent, originEdited, placeablesReplaced }: {
  chip: MatchChip | null
  tmPercent: number | null | undefined
  originEdited: boolean
  placeablesReplaced?: number | null
}) {
  if (chip == null) return null
  const spec = chipSpec(chip, tmPercent, originEdited, placeablesReplaced ?? 0)
  const AdaptedIcon = TM_ENTRY_PRESETS.placeables.Icon
  return (
    <TooltipProvider delay={200}>
      <Tooltip>
        <TooltipTrigger
          render={
            <Chip
              tabIndex={0}
              onMouseDown={e => e.preventDefault()}
              aria-label={spec.tip}
              color={spec.color}
              fill={spec.fill}
              className={spec.bold ? 'font-semibold' : undefined}
              data-testid={spec.testId}
              data-adapted={spec.adapted ? 'true' : undefined}
              icon={spec.adapted ? <AdaptedIcon aria-hidden /> : undefined}
            />
          }
        >
          {spec.label}
        </TooltipTrigger>
        <TooltipContent side="top">{spec.tip}</TooltipContent>
      </Tooltip>
    </TooltipProvider>
  )
}
