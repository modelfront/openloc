import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { Search, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { TooltipProvider } from '@/components/ui/tooltip'
import { RegexSearchHelp } from '../RegexSearchHelp'
import { VerticalDivider } from '@/components/ui/vertical-divider'
import { useFindReplace, type FindReplaceOptions } from '../../hooks/useFindReplace'
import type { EditorSearchState } from '../../hooks/useEditorRows'
import { DEFAULT_FILTERS, activeFilterGroups } from '../../lib/segment-filters'
import { CommentPill, NotePill, OriginPills, QAPills, StatusPills } from '../SegmentFilterPanel'
import {
  MoreFiltersButton, FilterCount, FindInput, FindTextButtons, IconToggle, InSelectionCheck, LockToggle,
  MatchLabel, ReplaceInput, FindFieldToggles, UndoReplaceAllButton, type FilterProps,
} from './parts'

/** The editor asks for a field: Ctrl/Cmd+F the Find field, Ctrl/Cmd+H Replace. */
export interface FocusRequest {
  field: 'find' | 'replace'
  n: number
}

interface Props extends FilterProps {
  searchState: EditorSearchState
  totalCount: number
  filteredCount: number
  /** View controls at the right end of the row. */
  actions?: ReactNode
  find: Omit<FindReplaceOptions, 'search' | 'onSearchChange' | 'searchState'>
  findInputRef: RefObject<HTMLInputElement | null>
  replaceInputRef: RefObject<HTMLInputElement | null>
  focusRequest: FocusRequest | null
  /** Where the Find and replace strip goes: the top of the grid card. */
  stripTarget: HTMLElement | null
  /** The job's language codes, which the Search in toggles show. */
  sourceLanguage: string
  targetLanguage: string
}

/**
 * The CAT editor's filter row: Find and replace, the filter pills, More (the
 * other filters) and the match count; the sort is on the grid's Source header. Find and replace opens as a
 * strip at the top of the grid; its Find field is the grid's text search, and
 * closing the strip keeps the search on.
 */
export function EditorToolbar(p: Props) {
  const fr = useFindReplace({
    ...p.find,
    search: p.filters,
    onSearchChange: p.onChange,
    searchState: p.searchState,
  })
  const [open, setOpen] = useState(false)

  // A shortcut opens the strip, then focuses its field once it renders.
  const [seenRequest, setSeenRequest] = useState(p.focusRequest)
  if (p.focusRequest !== seenRequest) {
    setSeenRequest(p.focusRequest)
    if (p.focusRequest) setOpen(true)
  }
  const handledRequest = useRef(0)
  const { focusRequest, findInputRef, replaceInputRef } = p
  useEffect(() => {
    if (!focusRequest || handledRequest.current === focusRequest.n) return
    const el = focusRequest.field === 'find' ? findInputRef.current : replaceInputRef.current
    if (!el) return
    handledRequest.current = focusRequest.n
    el.focus()
    el.select()
  }, [focusRequest, open, findInputRef, replaceInputRef])

  const searching = fr.search.searchText !== ''
  const close = () => {
    setOpen(false)
    fr.onClose()
  }

  const strip = (
    // Escape anywhere in the strip closes it, as ✕ does; the search stays on.
    <div className="bg-card border-b border-gray-200 dark:border-gray-700 px-2 py-1" data-testid="find-replace-bar"
      onKeyDown={e => { if (e.key === 'Escape' && !e.defaultPrevented) { e.stopPropagation(); close() } }}>
      <div className="flex items-center gap-1.5 flex-wrap">
        <FindInput fr={fr} inputRef={findInputRef} className="w-64"
          toggles={<FindFieldToggles fr={fr} sourceLanguage={p.sourceLanguage} targetLanguage={p.targetLanguage} />} />
        {fr.search.useRegex && <RegexSearchHelp variant="segments" />}
        <ReplaceInput fr={fr} inputRef={replaceInputRef} className="w-56" />
        <LockToggle fr={fr} />
        <FindTextButtons fr={fr} />
        <UndoReplaceAllButton fr={fr} />
        <MatchLabel fr={fr} />
        <InSelectionCheck fr={fr} />
        <IconToggle pressed={false} onToggle={close} label="Close (the search stays on)" className="ml-auto">
          <X className="size-3.5" />
        </IconToggle>
      </div>
    </div>
  )

  return (
    // A short delay, as elsewhere in the editor: a quick click on a toggle
    // does not flash its tooltip. The strip's portal keeps this context.
    <TooltipProvider delay={200}>
    <div className="mb-2" data-guide="editor.filters">
      <div className="flex items-start gap-2">
        {/* The filters wrap inside their own box: a window too narrow for them
            gives them a second row, and the actions keep the right end of the first. */}
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-2">
          {/* As tall as the actions' buttons, so the first row of filters centers on them. */}
          <span className="flex h-6 items-center">
            <Button variant="outline" size="sm" aria-expanded={open} onClick={() => (open ? close() : setOpen(true))}
              className="relative h-5.25 px-1.5 rounded text-[10px] [&_svg]:size-3" data-testid="find-strip-toggle">
              <Search />
              Find and replace
              {/* The search stays on while the strip is closed. */}
              {searching && !open && <span className="absolute -top-0.5 -right-0.5 size-1.5 rounded-full bg-primary" />}
            </Button>
          </span>
          <VerticalDivider />
          <div className="flex gap-0.5"><StatusPills filters={p.filters} onChange={p.onChange} statusCounts={p.statusCounts} /></div>
          <VerticalDivider />
          <div className="flex gap-0.5"><OriginPills filters={p.filters} onChange={p.onChange} /></div>
          <VerticalDivider />
          <div className="flex gap-0.5"><QAPills filters={p.filters} onChange={p.onChange} qaReportUnavailable={p.qaReportUnavailable} /></div>
          <VerticalDivider />
          <CommentPill filters={p.filters} onChange={p.onChange} commentCountsUnavailable={p.commentCountsUnavailable} />
          <NotePill filters={p.filters} onChange={p.onChange} />
          <VerticalDivider />
          <MoreFiltersButton f={p} />
          <FilterCount count={activeFilterGroups(p.filters) + (searching ? 1 : 0)} searchState={p.searchState}
            filteredCount={p.filteredCount} totalCount={p.totalCount} onClear={() => p.onChange(DEFAULT_FILTERS)} />
        </div>
        <div className="flex shrink-0 items-center gap-2">{p.actions}</div>
      </div>
      {open && p.stripTarget && createPortal(strip, p.stripTarget)}
    </div>
    </TooltipProvider>
  )
}
