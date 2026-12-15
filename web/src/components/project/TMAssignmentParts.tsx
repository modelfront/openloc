// The small display pieces of the TM assignment table.
import type { ReactNode } from 'react'
import { TMReversedChip } from '@/components/ui/chip-presets'
import { LanguagePair } from '@/components/ui/language-code'
import { Chip } from '@/components/ui/chip'
import { TM_LANGS_SHOWN, tmEntriesLabel } from '@/lib/tm-display'

// Read-only display of a TM's declared source → targets (first 5 + "+N"),
// mirroring the TM list. Shows an amber warning when the TM covers none of the
// project's target languages.
export function TMLangs({ tm, warn, reversed }: { tm?: { source_language?: string | null; target_languages?: string[] | null }; warn: boolean; reversed: boolean }) {
  const src = tm?.source_language
  const tgts = tm?.target_languages ?? []
  if (!src || tgts.length === 0) {
    return <span className="text-xs text-gray-400 dark:text-gray-500">no declared languages</span>
  }
  return (
    // A long list wraps inside the column instead of running under Read/Write.
    <span className="flex items-center gap-1 min-w-0">
      <span className="min-w-0 text-xs text-gray-500 dark:text-gray-400">
        <LanguagePair source={src} targets={tgts} max={TM_LANGS_SHOWN} />
      </span>
      {reversed && <TMReversedChip className="shrink-0" data-testid="tm-assignment-reversed" />}
      {warn && (
        <Chip
          color="yellow"
          tooltip="No target language in common with this project — this TM won't be used until its targets align."
          data-testid="tm-assignment-no-overlap"
          className="shrink-0 px-1"
          tabIndex={0}
        >
          ⚠
        </Chip>
      )}
    </span>
  )
}


/** Why the picker is empty: no TM left for the project's pairs, in either
 *  direction. One target names both pairs; with no target only forward TMs
 *  are offered. */
export function NoUnassignedTMs({ source, targets }: { source: string; targets: string[] }) {
  if (targets.length === 0) return <>No unassigned TMs with source <span className="font-mono uppercase">{source}</span>.</>
  return (
    <>
      No unassigned TMs for <LanguagePair source={source} targets={targets} /> or{' '}
      {targets.length === 1 ? <LanguagePair source={targets[0]} targets={source} /> : 'the reverse'}.
    </>
  )
}

/** A picker option's chip: the TM's size, and Reversed for a TM in the
 *  reverse language pair. */
export function pickerChip(entryCount: number | null | undefined, reversed: boolean): ReactNode {
  const size = entryCount != null ? tmEntriesLabel(entryCount) : undefined
  if (!reversed) return size
  return <span className="inline-flex items-center gap-1"><TMReversedChip />{size}</span>
}
