import type { DocumentContextMode } from '../../api'
import { StepSlider } from '@/components/ui/step-slider'

// How much of the file a request carries besides its own segments, as one
// slider: 0 is the batch alone, the numbers are nearby segments on each side,
// Max is the file (in sections when it is very large).

interface Stop {
  mode: DocumentContextMode
  /** Nearby segments on each side; set for `neighbors` only. */
  n?: number
  label: string
  /** A few words above the slider, short enough for one line. */
  caption: string
}

const DOCUMENT_CONTEXT_STOPS: Stop[] = [
  { mode: 'none', label: '0', caption: 'Batch only' },
  { mode: 'neighbors', n: 1, label: '1', caption: 'A little context' },
  { mode: 'neighbors', n: 2, label: '2', caption: 'Nearby context' },
  { mode: 'neighbors', n: 5, label: '5', caption: 'Balanced' },
  { mode: 'neighbors', n: 10, label: '10', caption: 'More context' },
  { mode: 'file', label: 'Max', caption: 'Whole file, cached' },
]

/** The neighbor count a new prompt starts with: the middle of the slider. */
export const DEFAULT_NEIGHBOR_COUNT = 5

/** The stop for a stored mode and count; a count between stops shows on the nearest. */
function stopIndex(mode: DocumentContextMode, n: number): number {
  const last = DOCUMENT_CONTEXT_STOPS.length - 1
  if (mode === 'none') return 0
  if (mode === 'file') return last
  let best = 1
  for (let i = 1; i < last; i++) {
    if (Math.abs(DOCUMENT_CONTEXT_STOPS[i].n! - n) < Math.abs(DOCUMENT_CONTEXT_STOPS[best].n! - n)) best = i
  }
  return best
}

const STOP_HELP: [string, string][] = [
  ['0', 'Only the segments being worked on'],
  ['1–10', 'That many segments before and after them'],
  ['Max', 'The whole file, cached so later requests cost less'],
]

/** What the stops mean, for the info tip beside the Document context title. */
export function DocumentContextInfo() {
  return (
    <div className="space-y-2">
      <p className="font-medium">How much of the file the model reads</p>
      <dl className="grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
        {STOP_HELP.map(([stop, text]) => (
          <div key={stop} className="contents">
            <dt className="font-semibold tabular-nums">{stop}</dt>
            <dd>{text}</dd>
          </div>
        ))}
      </dl>
      <p className="opacity-80">More context keeps terms consistent but costs more. The model only reads it, it never changes it.</p>
    </div>
  )
}

export function DocumentContextSlider({ mode, neighbors, onChange, readOnly }: {
  mode: DocumentContextMode
  neighbors: number
  onChange: (mode: DocumentContextMode, neighbors?: number) => void
  readOnly?: boolean
}) {
  const stop = stopIndex(mode, neighbors)
  // A count set through the API may sit between stops: name the real count.
  const between = mode === 'neighbors' && DOCUMENT_CONTEXT_STOPS[stop].n !== neighbors
  return (
    <StepSlider
      stops={DOCUMENT_CONTEXT_STOPS}
      value={stop}
      caption={between ? `${neighbors} nearby segments` : DOCUMENT_CONTEXT_STOPS[stop].caption}
      onChange={i => { const s = DOCUMENT_CONTEXT_STOPS[i]; onChange(s.mode, s.n) }}
      disabled={readOnly}
      aria-label="Document context"
      data-testid="document-context-slider"
    />
  )
}
