// JobLeverageStatusBar — always-visible status bar
// pinned to the bottom of the CAT editor. Shows the same bands as a new
// saved analysis of the project, but live (recomputed on every reload + on
// translation invalidation via the queryClient cache).
//
// One row: the job's size (segments · words) on the left, then the bands in
// the middle — each `<label>: <words> words`, with the Draft share as a
// subtle suffix when non-zero. Compact intentionally — this is a glanceable
// bar, not a table.

import { useQuery } from '@tanstack/react-query'
import { getJobLeverage, fuzzyBandLabel, type JobLeverage, type LeverageBand } from '../api/analyses'
import { queryKeys } from '../lib/query-keys'
import type { RepetitionStats } from '../types/editor'
import { CountMeta } from '@/components/ui/count-meta'

// Bottom padding a page needs so its content, scrollbars included, ends above
// the bar. Matches the bar's h-7.
export const LEVERAGE_BAR_CLEARANCE = 'pb-7'

// The match bands from New up to 101%, then Repetitions last. Saved analyses
// put Repetitions first; this bar reads left to right by leverage.
function barBands(l: JobLeverage): { id: string; label: string; band: LeverageBand }[] {
  return [
    { id: 'new', label: 'New', band: l.new },
    ...[...l.fuzzy].reverse().map(b => ({ id: `fuzzy_${b.min}`, label: fuzzyBandLabel(b), band: b })),
    { id: 'tm_100', label: '100%', band: l.tm_100 },
    { id: 'tm_101', label: '101%', band: l.tm_101 },
    { id: 'repetitions', label: 'Repetitions', band: l.repetitions },
  ]
}

interface Props {
  jobId: number
  // Repetition totals from the editor index (only later occurrences count).
  // The backend's repetition bands are always 0, so this prop overrides the
  // band's display when provided.
  localRepetitionStats?: RepetitionStats
  /** The job's size, shown first. */
  segmentCount: number
  wordCount: number
}

export default function JobLeverageStatusBar({ jobId, localRepetitionStats, segmentCount, wordCount }: Props) {
  const { data, isLoading } = useQuery({
    // Centralised key (queryKeys.job.leverage) so invalidateJobContext
    // refetches on confirm/save; the 15s poll catches edits the cache helper
    // doesn't see (e.g. another user editing the job from a different tab).
    queryKey: queryKeys.job.leverage(jobId),
    queryFn: () => getJobLeverage(jobId),
    refetchInterval: 15000,
    staleTime: 1000,
  })

  return (
    <div className="fixed bottom-0 left-0 right-0 z-30 h-7 bg-gray-900 text-gray-100 dark:bg-gray-950 border-t border-gray-700 dark:border-gray-800 text-[11px] font-mono">
      {/* Equal flex-1 sides keep the bands centred on the bar. */}
      <div className="no-scrollbar flex h-full items-center gap-4 overflow-x-auto overflow-y-hidden px-4" data-testid="job-leverage-bar">
        <CountMeta
          items={[{ count: segmentCount, noun: 'segment' }, { count: wordCount, noun: 'word' }]}
          className="flex-1 shrink-0 whitespace-nowrap text-white"
        />
        <div className="flex shrink-0 items-center gap-4">
        <span className="text-gray-400 shrink-0">Leverage:</span>
        {isLoading || !data ? (
          <span className="text-gray-500">loading…</span>
        ) : (
          barBands(data).map(b => {
            // FE-computed override for the Repetitions band — see Props comment.
            // The backend always returns 0 for repetitions today, so when the
            // parent provided local stats we use them. needsReview doesn't
            // apply to repetitions (they're a source-text relationship, not a
            // review state).
            if (b.id === 'repetitions' && localRepetitionStats) {
              return (
                <span key={b.id} className="shrink-0 whitespace-nowrap">
                  <span className="text-gray-400">{b.label}:</span>{' '}
                  <span className="text-white">{localRepetitionStats.words.toLocaleString()} words</span>
                  {localRepetitionStats.segments > 0 && (
                    <span className="text-gray-400"> ({localRepetitionStats.segments.toLocaleString()} seg)</span>
                  )}
                </span>
              )
            }
            const words = b.band.words
            const needsReview = b.band.words_needs_review
            return (
              <span key={b.id} className="shrink-0 whitespace-nowrap">
                <span className="text-gray-400">{b.label}:</span>{' '}
                <span className="text-white">{words.toLocaleString()} words</span>
                {needsReview > 0 && (
                  <span className="text-amber-400"> ({needsReview.toLocaleString()} Draft)</span>
                )}
              </span>
            )
          })
        )}
        </div>
        <div className="flex-1" />
      </div>
    </div>
  )
}
