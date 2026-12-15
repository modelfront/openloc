import { useState, useEffect } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { toast } from 'sonner'
import { findReplace, findMatches, replaceOne, type ApiError, type FindOptions } from '../api'
import { replaceSummary } from '../lib/find-replace'
import { changedCount, type FileChanges } from '../lib/bulk-undo'
import {
  findInJobs, replaceAllInJobs, replaceOneInJob, scopeReplaceSummary, type FindReplaceJobs, type ScopeReplaceResult,
} from '../lib/find-replace-scope'
import { getRegexError, type TextSearchOptions } from '../lib/text-search'
import { errorText } from '@/lib/error-text'
import type { EditorSearchState } from './useEditorRows'
import { undoToast } from '../lib/undo-toast'

const findReplaceSchema = z.object({
  replaceText: z.string(),
  includeLocked: z.boolean(),
  inSelection: z.boolean(),
})
type FindReplaceFormValues = z.infer<typeof findReplaceSchema>

const REPLACE_ALL_TOAST = 'find-replace-all'

/** The grid's text search, which the Find field drives. */
export interface FindSearch extends Omit<TextSearchOptions, 'exactMatch'> {
  searchText: string
}

export interface FindReplaceOptions {
  /** The editor's jobs: one, or the files opened together. */
  jobs: FindReplaceJobs
  /** The committed search: the grid shows only the segments it matches. */
  search: FindSearch
  /** Commits the Find text or a search option; the grid filters on it. */
  onSearchChange: (patch: Partial<FindSearch>) => void
  /** Where the server search for the committed text stands. */
  searchState?: EditorSearchState
  onHighlight: (term: string | null) => void
  onScrollToTranslation: (translationId: number) => void
  onDeactivate: () => void
  /** A replace landed in at least one file. */
  onComplete: (result: ScopeReplaceResult) => void
  /** A job's task-edit guard refused a replace; without it the refusal is a plain error toast. */
  onTaskLocked?: (err: ApiError, jobId: number) => void
  /** A Replace all landed; `changed` is what its Undo puts back. */
  onReplacedAll?: (changed: FileChanges[]) => void
  /** Puts the last Replace all back. With it, the Replace all toast and the
   *  strip offer Undo. */
  onUndoReplaceAll?: () => void
  /** Segments the last Replace all can put back; the strip offers Undo while
   *  there are any. */
  undoCount?: number
  /** Find only: the task cannot be edited, so the replace field and buttons are hidden. */
  readOnly?: boolean
  /** The editor's segment selection on screen (translation ids). When present,
   *  an "In selection" option limits find and replace to it. */
  selectedIds?: readonly number[]
  /** Ticks "In selection" each time it grows: the selection bar's Find and
   *  replace asks for it. */
  inSelectionRequest?: number
  /** Owner/admin: with "Include locked", replace writes locked segments too
   *  and unlocks them. Only changes the hint; the server enforces the rule. */
  canReplaceLocked?: boolean
}

/**
 * The editor's find and replace. The Find text is the grid's text search:
 * committing it filters the grid to the segments it matches. Find (next),
 * Find All, Replace and Replace all then work in the translations, as plain
 * text; `replaceOff` says when they cannot (a source-only or regex search).
 */
export function useFindReplace({
  jobs, search, onSearchChange, searchState = null,
  onHighlight, onScrollToTranslation, onDeactivate, onComplete, onTaskLocked,
  readOnly = false, selectedIds = [], inSelectionRequest = 0, canReplaceLocked = false,
  onReplacedAll, onUndoReplaceAll, undoCount = 0,
}: FindReplaceOptions) {
  const {
    register,
    getValues,
    watch,
    setValue,
    formState: { isSubmitting },
  } = useForm<FindReplaceFormValues>({
    resolver: zodResolver(findReplaceSchema),
    defaultValues: { replaceText: '', includeLocked: false, inSelection: false },
  })
  const [findDraft, setFindDraft] = useState(search.searchText)
  // Find and replace act on the text in the field. Clicking one of them also
  // commits it as the grid's search (the field's blur), but they do not wait
  // for that commit to land.
  const findText = findDraft
  const replaceField = register('replaceText')
  const replaceOff = !search.searchTarget || search.useRegex
  const replaceOffHint = 'Find and replace work in the translation, without regex. Set Search in to Both or Translation and turn Regex off.'
  const regexError = search.useRegex && findDraft.trim() !== '' ? getRegexError(findDraft) : null
  const hasSelection = selectedIds.length > 0
  // Stays visible while ticked, even when the selection empties, so it can be unticked.
  const showInSelection = hasSelection || watch('inSelection')

  const [matchIds, setMatchIds] = useState<number[]>([])
  const [currentIdx, setCurrentIdx] = useState(-1)
  const [busy, setBusy] = useState(false)

  // The search can change from outside (the filter bar's Clear).
  const [shownText, setShownText] = useState(search.searchText)
  if (shownText !== search.searchText) {
    setShownText(search.searchText)
    setFindDraft(search.searchText)
  }

  useEffect(() => {
    if (inSelectionRequest > 0) setValue('inSelection', true)
  }, [inSelectionRequest, setValue])

  // The rows to work on: every row (undefined), or the selection. With "In
  // selection" ticked and nothing selected on screen it refuses (null)
  // rather than widen the scope to every row.
  const scopeIds = (): readonly number[] | undefined | null => {
    if (!getValues().inSelection) return undefined
    if (!hasSelection) {
      toast.warning('No selected segments on screen. Untick "In selection" to search every segment.')
      return null
    }
    return selectedIds
  }

  const findOptions = (): FindOptions => ({ caseSensitive: search.caseSensitive, includeLocked: getValues().includeLocked, viewTaskIds: jobs.viewTaskIds })

  const searchIds = async (findText: string): Promise<number[] | null> => {
    const ids = scopeIds()
    if (ids === null) return null
    return findInJobs(jobs, (jobId, part) => findMatches(jobId, findText, findOptions(), part).then(r => r.translation_ids ?? []), ids)
  }

  const clearMatches = () => {
    setMatchIds([])
    setCurrentIdx(-1)
    onHighlight(null)
  }

  // Matches belong to the search they were found with.
  const [matchedFor, setMatchedFor] = useState({ text: findText, caseSensitive: search.caseSensitive })
  if (matchedFor.text !== findText || matchedFor.caseSensitive !== search.caseSensitive) {
    setMatchedFor({ text: findText, caseSensitive: search.caseSensitive })
    setMatchIds([])
    setCurrentIdx(-1)
  }
  useEffect(() => { onHighlight(null) }, [findText, search.caseSensitive, onHighlight])

  const commitFind = () => {
    if (findDraft !== search.searchText) onSearchChange({ searchText: findDraft })
  }

  // A search flag: changing it drops the matches found with the old value.
  const flag = (name: 'includeLocked' | 'inSelection') => ({
    checked: watch(name),
    onChange: (checked: boolean) => {
      setValue(name, checked)
      clearMatches()
    },
  })

  const replaceFailed = (err: unknown, fallback: string) => {
    toast.error((err instanceof Error && err.message) || fallback)
  }
  // Each file whose task refused the write says so; false when no file was
  // written, and then a file that failed for another reason says why too.
  const reportLocked = (out: ScopeReplaceResult) => {
    for (const { jobId, err } of out.locked) {
      if (onTaskLocked) onTaskLocked(err, jobId)
      else toast.error(err.message)
    }
    if (out.writtenJobs.length > 0) return true
    if (out.failed.length > 0) replaceFailed(out.failed[0], 'Replace failed')
    return false
  }

  const doFindAll = async () => {
    if (findText === '') return
    setBusy(true)
    try {
      const ids = await searchIds(findText)
      if (!ids) return
      setMatchIds(ids)
      if (ids.length === 0) {
        toast.info('No matches found')
        setCurrentIdx(-1)
        onHighlight(null)
      } else {
        setCurrentIdx(-1) // Find All highlights only — no segment activation
        onHighlight(findText)
        onDeactivate() // Deselect any active segment so user sees highlights only
        // Blur the search input so user sees only highlights, not a blinking cursor
        if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
      }
    } catch (err) {
      toast.error(errorText(err, 'Find failed'))
    } finally {
      setBusy(false)
    }
  }

  // --- Find (next): if no matches yet → Find All. Otherwise advance. ---
  const doFindNext = async () => {
    if (matchIds.length === 0) {
      if (findText === '') return
      setBusy(true)
      try {
        const ids = await searchIds(findText)
        if (!ids) return
        setMatchIds(ids)
        if (ids.length === 0) {
          toast.info('No matches found')
          setCurrentIdx(-1)
          onHighlight(null)
        } else {
          setCurrentIdx(0)
          onHighlight(findText)
          onScrollToTranslation(ids[0])
        }
      } catch (err) {
        toast.error(errorText(err, 'Find failed'))
      } finally {
        setBusy(false)
      }
      return
    }
    const nextIdx = (currentIdx + 1) % matchIds.length
    setCurrentIdx(nextIdx)
    onScrollToTranslation(matchIds[nextIdx])
  }

  const doReplace = async () => {
    const { replaceText } = getValues()
    if (findText === '') return

    if (matchIds.length === 0) {
      await doFindAll()
      return
    }
    if (currentIdx < 0 || currentIdx >= matchIds.length) return

    setBusy(true)
    try {
      const targetId = matchIds[currentIdx]
      const out = await replaceOneInJob(jobs, targetId, (jobId, id) => replaceOne(jobId, findText, replaceText, findOptions(), id))
      if (!reportLocked(out)) return
      // A match left alone (locked, crosses a tag, changed meanwhile) says why.
      if (out.result.segments === 0) toast.warning(replaceSummary(out.result))

      const remaining = matchIds.filter(id => id !== targetId)
      setMatchIds(remaining)

      if (remaining.length > 0) {
        const newIdx = currentIdx >= remaining.length ? 0 : currentIdx
        setCurrentIdx(newIdx)
        onScrollToTranslation(remaining[newIdx])
      } else {
        setCurrentIdx(-1)
        onHighlight(null)
        toast.success('All matches replaced')
      }
      onComplete(out)
    } catch (err) {
      replaceFailed(err, 'Replace failed')
    } finally {
      setBusy(false)
    }
  }

  const doReplaceAll = async () => {
    const { replaceText } = getValues()
    if (findText === '') return
    setBusy(true)
    try {
      const ids = scopeIds()
      if (ids === null) return
      const out = await replaceAllInJobs(jobs, (jobId, part) => findReplace(jobId, findText, replaceText, findOptions(), part), ids)
      if (!reportLocked(out)) return
      onReplacedAll?.(out.changed)
      const summary = scopeReplaceSummary(out)
      // One id, so every run's toast replaces the last one's. sonner merges an
      // update into the toast it replaces, so a run with nothing to undo sets
      // the Undo and its longer duration back explicitly, or the last run's
      // would stay on screen.
      // The strip keeps the Undo after the toast is gone.
      const undo = onUndoReplaceAll && {
        id: REPLACE_ALL_TOAST,
        ...(changedCount(out.changed) > 0
          ? undoToast(() => void onUndoReplaceAll())
          : { duration: undefined, action: undefined }),
      }
      const show = out.result.segments > 0 && out.locked.length + out.failed.length === 0 ? toast.success : toast.warning
      if (undo) show(summary, undo)
      else show(summary)
      setMatchIds([])
      setCurrentIdx(-1)
      onHighlight(null)
      onComplete(out)
    } catch (err) {
      replaceFailed(err, 'Replace all failed')
    } finally {
      setBusy(false)
    }
  }

  const matchCount = matchIds.length
  const positionLabel = matchCount > 0 && currentIdx >= 0
    ? `${currentIdx + 1}/${matchCount}`
    : matchCount > 0
      ? `${matchCount} match${matchCount !== 1 ? 'es' : ''}`
      : null

  const toggleFlag = (name: 'includeLocked' | 'inSelection') => {
    setValue(name, !getValues()[name])
    clearMatches()
  }

  return {
    search, onSearchChange, searchState, readOnly, canReplaceLocked,
    findDraft, setFindDraft, commitFind, regexError,
    /** Enter in Find: the first filters the grid; once it shows the text, the next finds the next match. */
    onFindEnter: () => {
      if (findDraft !== search.searchText) commitFind()
      else if (!replaceOff) void doFindNext()
    },
    clearFind: () => { setFindDraft(''); onSearchChange({ searchText: '' }) },
    /** The strip closes: the matches and their highlight go, and Include
     *  locked and In selection are off when it opens again. The search stays. */
    onClose: () => {
      clearMatches()
      setValue('includeLocked', false)
      setValue('inSelection', false)
    },
    replaceField, flag, toggleFlag,
    includeLocked: watch('includeLocked'), inSelection: watch('inSelection'),
    showInSelection, selectedCount: selectedIds.length,
    doFindNext, doFindAll, doReplace, doReplaceAll,
    busy, isSubmitting, currentIdx, replaceOff, replaceOffHint, positionLabel,
    onUndoReplaceAll, undoCount,
  }
}

export type FindReplace = ReturnType<typeof useFindReplace>
