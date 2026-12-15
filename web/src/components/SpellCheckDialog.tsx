import { errorText } from '@/lib/error-text'
import { useState, useRef, useCallback, useEffect, useEffectEvent, useMemo } from 'react'
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from '@/components/ui/dialog'
import { Progress } from '@/components/ui/progress'
import { Button } from '@/components/ui/button'
import { toast } from 'sonner'
import { Undo2 } from 'lucide-react'
import { replaceFindings, runSpellcheck, type SpellError } from '../lib/spellcheck-run'
import {
  resolveRunScope, scopeIncludesLocked, allowedRunScope, DEFAULT_RUN_SCOPE,
  type SpellRunScope, type SpellFixActions,
} from '../lib/spellcheck-scope'
import { count } from '../lib/plural'
import { shiftFindingsAfterFix } from '../lib/spellcheck-apply'
import SpellFixFields from './SpellFixFields'
import type { SpellcheckJobResult } from '../api/spellcheck'
import type { SpellLanguageNote } from '../lib/spellcheck-language'
import { useLatestRef } from '../hooks/useLatestRef'
import { RadioOption } from '@/components/ui/radio-option'

/**
 * Spell check review dialog — walk each finding, one at a time.
 *
 * Form factor is a blocking modal (Word's "Spelling" dialog), chosen over the
 * Find & Replace-style bar. A modal hides the segment grid, so the source text
 * is shown INSIDE the dialog: deciding between `morgen` and `Morgan` needs the
 * source, and it's the column the modal covers.
 *
 * Applying a fix is delegated upward via `onApply` / `onApplyAll` because the
 * write path differs by segment: the row currently open in an editor must be
 * corrected through that editor so its draft stays coherent, while closed rows
 * go through the bulk draft endpoint. CATEditor owns both.
 *
 * Locked segments are skipped unless the user picks "All segments (includes
 * locked)"; that scope asks the server to check and write them. It is offered
 * only to owners and admins — the roles the server lets write through a lock —
 * and stays in place, disabled with the reason, for everyone else.
 */

type Phase = 'scope' | 'running' | 'review' | 'done'

const EMPTY_SELECTION: ReadonlySet<number> = new Set()

export interface SpellCheckDialogProps {
  open: boolean
  onClose: () => void
  /**
   * Checks one chunk of translation ids against the server: one job's
   * endpoint, or each file's own in a multi-file editor (checkByJob). The
   * server skips locked segments unless `includeLocked` is set.
   */
  check: (ids: number[], signal: AbortSignal | undefined, opts: { includeLocked: boolean }) => Promise<SpellcheckJobResult>
  /**
   * Word-level actions shared with the inline fix panel. The dictionary write
   * goes through here rather than being called directly, so both surfaces
   * produce the same toast and error handling; `canWriteLocked` decides whether
   * the all-segments scope is offered. Absent, nothing writes a locked row.
   */
  spellFixActions?: SpellFixActions
  /** Segment ids in document order (unfiltered). */
  segmentIds: number[]
  /** Indices the filter bar currently shows. */
  filteredIndices: number[]
  /** segment_id → translation row. */
  translationBySegment: Map<number, { id: number; status: string; locked?: boolean }>
  /** True when the filter bar has an active filter (enables the third scope). */
  filterActive: boolean
  /** The editor's segment selection on screen (translation ids); enables the
   *  "Selected segments" scope. */
  selectedIds?: ReadonlySet<number>
  /** The scope chosen when the dialog opens. Default: non-locked segments. */
  initialScope?: SpellRunScope
  /** Flush any pending editor draft before reading or writing text. */
  beforeRun: () => Promise<void>
  /** Bring a segment into view behind the modal as the user navigates. */
  onNavigate: (translationId: number) => void
  /** Apply one correction; `includeLocked` lets it write a locked segment.
   *  Resolves false if it couldn't be applied. */
  onApply: (error: SpellError, replacement: string, includeLocked: boolean) => Promise<boolean>
  /** Apply every listed correction at once, and report the result: its toast
   *  is the caller's, with the Undo. Resolves the number applied. */
  onApplyAll: (errors: SpellError[], replacement: string, includeLocked: boolean) => Promise<number>
  /**
   * The Undo of the last Change all (or of the fix menu's last wide scope):
   * how many segments it can put back, the call that does it, and the
   * translations the last Undo put back — a new array after each Undo,
   * whether this dialog's button ran it or the toast's.
   */
  undo?: { count: number; run: () => Promise<void>; reverted: readonly number[] }
  /** Review only: the task cannot be edited, so the findings offer no fix. */
  readOnly?: boolean
  /** What the editor says about the spell check language (useSpellLanguageNote). */
  languageNote?: SpellLanguageNote
}

export default function SpellCheckDialog(props: SpellCheckDialogProps) {
  const {
    open, onClose, check, spellFixActions, segmentIds, filteredIndices,
    translationBySegment, filterActive, beforeRun,
    onNavigate, onApply, onApplyAll, undo, readOnly = false,
    selectedIds = EMPTY_SELECTION, initialScope = DEFAULT_RUN_SCOPE, languageNote,
  } = props

  const canWriteLocked = spellFixActions?.canWriteLocked ?? false
  const [phase, setPhase] = useState<Phase>('scope')
  const [scope, setScope] = useState<SpellRunScope>(() => allowedRunScope(initialScope, canWriteLocked))
  // The scope only changes in the scope phase, so it is the running check's.
  const includeLocked = scopeIncludesLocked(scope)
  const lockedCount = useMemo(
    () => segmentIds.filter(id => translationBySegment.get(id)?.locked).length,
    [segmentIds, translationBySegment],
  )
  const [progress, setProgress] = useState({ done: 0, total: 0 })
  // How far the check of the segments an Undo put back is; null when none runs.
  const [recheck, setRecheck] = useState<{ done: number; total: number } | null>(null)
  const [errors, setErrors] = useState<SpellError[]>([])
  const errorsRef = useLatestRef(errors)
  const [index, setIndex] = useState(0)
  const [failed, setFailed] = useState(0)
  const [busy, setBusy] = useState(false)

  // Session-scoped ignores, on top of the persisted project dictionary. "Ignore
  // once" only advances; this set is what "Ignore all" adds to immediately so
  // the rest of the run reflects the decision without waiting on a round-trip.
  const ignoredWords = useRef<Set<string>>(new Set())
  const abortRef = useRef<AbortController | null>(null)

  const reset = useCallback(() => {
    abortRef.current?.abort()
    abortRef.current = null
    setPhase('scope')
    setScope(allowedRunScope(initialScope, canWriteLocked))
    setProgress({ done: 0, total: 0 })
    setRecheck(null)
    setErrors([])
    setIndex(0)
    setFailed(0)
    setBusy(false)
    ignoredWords.current = new Set()
  }, [initialScope, canWriteLocked])

  useEffect(() => {
    if (open) reset()
  }, [open, reset])

  const handleClose = () => {
    abortRef.current?.abort()
    onClose()
  }

  // Where each translation's segment is in the document.
  const segmentOf = useMemo(() => {
    const index = new Map<number, number>()
    const id = new Map<number, number>()
    segmentIds.forEach((segmentId, i) => {
      const t = translationBySegment.get(segmentId)
      if (!t) return
      index.set(t.id, i)
      id.set(t.id, segmentId)
    })
    return {
      segmentIdFor: (translationId: number) => id.get(translationId) ?? 0,
      segmentIndexFor: (translationId: number) => index.get(translationId) ?? -1,
    }
  }, [segmentIds, translationBySegment])

  const start = async () => {
    // Any unsaved editor draft has to land first, or we'd check stale text and
    // then write corrections that the autosave overwrites a moment later.
    await beforeRun()

    const ids = resolveRunScope(scope, filteredIndices, segmentIds, translationBySegment, selectedIds)
    if (ids.length === 0) {
      toast.info('No segments to check in that scope')
      return
    }

    const controller = new AbortController()
    abortRef.current = controller
    setPhase('running')
    setProgress({ done: 0, total: ids.length })

    try {
      const result = await runSpellcheck({
        translationIds: ids,
        ignoredWords: ignoredWords.current,
        check: (chunkIds, signal) => check(chunkIds, signal, { includeLocked }),
        ...segmentOf,
        signal: controller.signal,
        onProgress: (done, total) => setProgress({ done, total }),
      })

      if (result.aborted) {
        setPhase('scope')
        return
      }

      setErrors(result.errors)
      setFailed(result.failed)
      setIndex(0)
      setPhase(result.errors.length > 0 ? 'review' : 'done')
      if (result.errors.length > 0) onNavigate(result.errors[0].translationId)
    } catch (err) {
      setPhase('scope')
      // An aborted request fails too; the user asked for that.
      if (controller.signal.aborted) return
      // Surface the failure; a silent failure reads as a broken feature.
      toast.error(errorText(err, 'Spell check failed'))
    }
  }

  const current = errors[index]

  const [replacement, setReplacement] = useState('')
  useEffect(() => {
    setReplacement(current?.suggestions[0] ?? '')
  }, [current])

  const advance = useCallback((from: number, remaining: SpellError[]) => {
    if (remaining.length === 0) {
      setPhase('done')
      return
    }
    const next = Math.min(from, remaining.length - 1)
    setIndex(next)
    onNavigate(remaining[next].translationId)
  }, [onNavigate])

  /** Drop the findings `predicate` matches. After a fix, `fixed` (written
   *  with `replacement`) moves the same segments' other findings to the
   *  corrected text, so their next fix lands on their word. */
  const dropErrors = (
    predicate: (e: SpellError) => boolean,
    from: number,
    fix?: { fixed: SpellError[]; replacement: string },
  ) => {
    setErrors(prev => {
      const kept = prev.filter(e => !predicate(e))
      const remaining = fix ? shiftFindingsAfterFix(kept, fix.fixed, fix.replacement) : kept
      advance(from, remaining)
      return remaining
    })
  }

  const ignoreOnce = () => {
    if (index + 1 >= errors.length) {
      setPhase('done')
      return
    }
    setIndex(index + 1)
    onNavigate(errors[index + 1].translationId)
  }

  const ignoreAll = async () => {
    if (!current) return
    const word = current.word
    ignoredWords.current.add(word)
    dropErrors(e => e.word === word, index)

    // Persisted per project + language so the decision outlives this run.
    await spellFixActions?.ignoreInProject(word)
  }

  const change = async (replacement: string) => {
    if (!current) return
    setBusy(true)
    try {
      const ok = await onApply(current, replacement, includeLocked)
      if (!ok) {
        toast.error('Could not apply that correction to this segment')
        return
      }
      dropErrors(e => e === current, index, { fixed: [current], replacement })
    } finally {
      setBusy(false)
    }
  }

  const changeAll = async (replacement: string) => {
    if (!current) return
    const word = current.word
    const matching = errors.filter(e => e.word === word)
    setBusy(true)
    try {
      const applied = await onApplyAll(matching, replacement, includeLocked)
      // When only some segments took the fix, their findings may move wrongly;
      // the write then refuses them as changed since the check.
      dropErrors(e => e.word === word, index, applied > 0 ? { fixed: matching, replacement } : undefined)
    } finally {
      setBusy(false)
    }
  }

  /**
   * The segments an Undo put back hold their misspellings again, so a review
   * checks them once more and goes to the first finding in them. The running
   * view shows how far the check is; Cancel, or closing the dialog, aborts it
   * and leaves the list as it was.
   */
  const recheckReverted = useEffectEvent(async (ids: readonly number[]) => {
    if (!open || (phase !== 'review' && phase !== 'done')) return
    const controller = new AbortController()
    abortRef.current = controller
    setRecheck({ done: 0, total: ids.length })
    try {
      const result = await runSpellcheck({
        translationIds: [...ids],
        ignoredWords: ignoredWords.current,
        check: (chunkIds, signal) => check(chunkIds, signal, { includeLocked }),
        ...segmentOf,
        signal: controller.signal,
        onProgress: (done, total) => setRecheck({ done, total }),
      })
      if (result.aborted) return
      // The list as it is now: a fix can land while the check runs.
      const merged = replaceFindings(errorsRef.current, ids, result.errors)
      setErrors(merged)
      setFailed(n => n + result.failed)
      const reverted = new Set(ids)
      const first = merged.findIndex(e => reverted.has(e.translationId))
      if (first < 0) {
        // Nothing to show in them, and their old findings are gone: the
        // review goes on from where it was, inside the shorter list.
        if (phase === 'review') advance(index, merged)
        return
      }
      setIndex(first)
      setPhase('review')
      onNavigate(merged[first].translationId)
    } catch (err) {
      if (!controller.signal.aborted) toast.error(errorText(err, 'Spell check failed'))
    } finally {
      setRecheck(null)
    }
  })
  const reverted = undo?.reverted
  const seenReverted = useRef(reverted)
  useEffect(() => {
    if (!reverted || reverted === seenReverted.current) return
    seenReverted.current = reverted
    void recheckReverted(reverted)
  }, [reverted])

  const undoButton = (className?: string) => !readOnly && undo && undo.count > 0 && (
    <Button
      variant="outline" size="sm" className={className} startIcon={<Undo2 />} disabled={busy}
      onClick={() => void undo.run()} data-testid="spellcheck-undo-change-all"
    >
      Undo last Change all ({count(undo.count, 'segment')})
    </Button>
  )

  // The check after an Undo takes the dialog over, like a run.
  const shown: Phase = recheck ? 'running' : phase
  const shownProgress = recheck ?? progress

  const occurrences = current ? errors.filter(e => e.word === current.word).length : 0
  const fix = replacement.trim()

  return (
    <Dialog open={open} onOpenChange={v => !v && handleClose()}>
      <DialogContent draggable className="sm:max-w-xl" data-testid="spellcheck-dialog">
        <DialogHeader>
          <DialogTitle>Spell check</DialogTitle>
          <DialogDescription>
            {shown === 'scope' && 'Choose which segments to check.'}
            {shown === 'running' && 'Checking segments…'}
            {shown === 'review' && `Error ${index + 1} of ${errors.length}`}
            {shown === 'done' && 'Nothing left to review.'}
          </DialogDescription>
        </DialogHeader>

        {languageNote && (
          <p className="text-xs text-muted-foreground" data-testid="spellcheck-language-note">{languageNote.text}</p>
        )}

        {shown === 'scope' && (
          <div className="space-y-3">
            <div className="space-y-2" role="radiogroup" aria-label="Check scope">
              <RadioOption
                name="spellcheck-scope"
                value="nonlocked" current={scope} onChange={setScope}
                label="Non-locked segments"
                hint={count(segmentIds.length - lockedCount, 'segment')}
              />
              <RadioOption
                name="spellcheck-scope"
                value="all" current={scope} onChange={setScope}
                label="All segments (includes locked)"
                hint={canWriteLocked
                  ? `${count(segmentIds.length, 'segment')}${lockedCount > 0 ? `, ${lockedCount} locked` : ''}`
                  : 'Owners and admins only'}
                disabled={!canWriteLocked}
              />
              <RadioOption
                name="spellcheck-scope"
                value="filtered" current={scope} onChange={setScope}
                label="Matches current filter"
                hint={filterActive
                  ? `${count(filteredIndices.length, 'segment')} visible · locked ones skipped`
                  : 'No filter active'}
                disabled={!filterActive}
              />
              <RadioOption
                name="spellcheck-scope"
                value="selected" current={scope} onChange={setScope}
                label="Selected segments"
                hint={selectedIds.size > 0
                  ? `${count(selectedIds.size, 'segment')} selected · locked ones skipped`
                  : 'No segments selected'}
                disabled={selectedIds.size === 0}
              />
            </div>
            <div className="flex items-center gap-2 pt-2">
              {undoButton()}
              <div className="ml-auto flex gap-2">
                <Button variant="outline" size="sm" onClick={handleClose}>Cancel</Button>
                <Button size="sm" onClick={start} data-testid="spellcheck-start">Check spelling</Button>
              </div>
            </div>
          </div>
        )}

        {shown === 'running' && (
          <div className="space-y-3">
            <Progress
              value={shownProgress.total ? (shownProgress.done / shownProgress.total) * 100 : 0}
              aria-label="Spell check progress"
              aria-valuetext={`${shownProgress.done} of ${shownProgress.total} segments`}
            />
            <p className="text-xs text-gray-500 dark:text-gray-400 tabular-nums">
              {shownProgress.done} of {shownProgress.total} segments
            </p>
            <div className="flex justify-end">
              <Button variant="outline" size="sm" onClick={() => abortRef.current?.abort()}>
                Cancel
              </Button>
            </div>
          </div>
        )}

        {shown === 'review' && current && (
          <div className="space-y-3">
            <SpellFixFields
              sourceText={current.sourceText}
              targetText={current.targetText}
              offset={current.offset}
              length={current.length}
              message={current.message}
              suggestions={current.suggestions}
              replacement={replacement}
              onReplacementChange={setReplacement}
              disabled={busy || readOnly}
            />

            <div className="grid grid-cols-2 gap-2 pt-1">
              <Button variant="outline" size="sm" onClick={ignoreOnce} disabled={busy}>
                Ignore once
              </Button>
              {!readOnly && (
                <Button
                  size="sm" disabled={busy || !fix}
                  onClick={() => change(fix)}
                  data-testid="spellcheck-change"
                >
                  Change
                </Button>
              )}
              <Button variant="outline" size="sm" onClick={ignoreAll} disabled={busy}>
                Ignore all{occurrences > 1 ? ` (${occurrences})` : ''}
              </Button>
              {!readOnly && (
                <Button
                  variant="outline" size="sm" disabled={busy || !fix}
                  onClick={() => changeAll(fix)}
                  data-testid="spellcheck-change-all"
                >
                  Change all{occurrences > 1 ? ` (${occurrences})` : ''}
                </Button>
              )}
              {undoButton('col-span-2')}
            </div>

            <FootNotes failed={failed} />
          </div>
        )}

        {shown === 'done' && (
          <div className="space-y-3">
            <p className="text-sm text-gray-600 dark:text-gray-400" data-testid="spellcheck-done-summary">
              {doneSummary(errors.length, progress.total, languageNote)}
            </p>
            <FootNotes failed={failed} />
            <div className="flex items-center gap-2">
              {undoButton()}
              <div className="ml-auto flex gap-2">
                <Button variant="outline" size="sm" onClick={() => setPhase('scope')}>Check again</Button>
                <Button size="sm" onClick={handleClose}>Done</Button>
              </div>
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}


/** The done phase's line; a run in a language without spell check never reads as clean. */
function doneSummary(found: number, checked: number, languageNote: SpellLanguageNote | undefined): string {
  if (found > 0 || checked === 0) return 'All findings reviewed.'
  if (languageNote?.unsupported) return 'No segments were checked.'
  return `No spelling issues found in ${checked} segment${checked === 1 ? '' : 's'}.`
}

/**
 * Unchecked segments are reported so a partial run never reads as clean.
 */
function FootNotes({ failed }: { failed: number }) {
  if (failed === 0) return null
  return (
    <div className="text-xs text-amber-700 dark:text-amber-400 space-y-0.5" data-testid="spellcheck-notes">
      <p>{failed} segment{failed === 1 ? '' : 's'} could not be checked.</p>
    </div>
  )
}
