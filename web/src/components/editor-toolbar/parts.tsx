import type { ReactElement, ReactNode, Ref, RefObject } from 'react'
import { CaseSensitive, Check, ListFilter, Lock, LockOpen, Regex, Search, Undo2 } from 'lucide-react'
import { DropdownMenu, DropdownMenuContent, DropdownMenuGroup, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { Input } from '@/components/ui/input'
import { VerticalDivider } from '@/components/ui/vertical-divider'
import { LanguageCode } from '@/components/ui/language-code'
import { Popover, PopoverContent, PopoverTitle, PopoverTrigger } from '@/components/ui/popover'
import { Tooltip, TooltipContent, TooltipTrigger, Hint } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'
import { ClearFiltersButton } from '../list/ClearFiltersButton'
import type { FindReplace } from '../../hooks/useFindReplace'
import { SegmentFilterPanel } from '../SegmentFilterPanel'
import { activeFilterGroups, type SegmentFilters } from '../../lib/segment-filters'
import type { SegmentSort, SortOption } from '../../lib/segment-sort'
import type { EditorSearchState } from '../../hooks/useEditorRows'
import type { EditorId } from '../../lib/editor-scope'
import { count } from '../../lib/plural'

/** An icon button that turns on and off, named by its tooltip. */
export function IconToggle({ pressed, onToggle, label, children, testId, className, variant = 'ghost', size = 'icon-xs' }: {
  pressed: boolean
  onToggle: () => void
  label: string
  children: ReactNode
  testId?: string
  className?: string
  /** `outline` gives it a button's frame, beside the fields. */
  variant?: 'ghost' | 'outline'
  size?: 'icon-xs' | 'icon-sm'
}) {
  return (
    <Tooltip>
      <TooltipTrigger render={
        <Button
          variant={variant}
          size={size}
          aria-pressed={pressed}
          aria-label={label}
          onClick={onToggle}
          data-testid={testId}
          className={className}
        />
      }>
        {children}
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  )
}

// The toggles inside a search field are a size down and sit edge to edge
// (here, and the list search's .* in RegexSearchHelp).
export const IN_FIELD = 'size-5 rounded-sm'

/** The name of every .* regex toggle. */
export const REGEX_TOGGLE_LABEL = 'Use regular expression'

// A code-wide toggle at the height of the field's other toggles. An off side
// is dimmed, so the lit codes alone say where the search looks.
const CODE_TOGGLE = 'h-5 w-auto min-w-5 px-1 rounded-sm text-muted-foreground'

/**
 * The code a side shows: the base language ("EN" for en-US), or the whole
 * locale when both sides share a base (en-US → en-GB), so they stay apart.
 */
function shownCode(locale: string, other: string) {
  const base = (code: string) => code.split(/[-_]/)[0]
  return base(locale) === base(other) ? locale : base(locale)
}

function sideLabel(side: string, locale: string, on: boolean, otherOn: boolean) {
  const code = locale.toUpperCase()
  if (!on) return `Also search the ${side} (${code})`
  if (!otherOn) return `Searching the ${side} only (${code})`
  return `Searching the ${side} (${code})`
}

/**
 * "Search in" as the job's own language codes: lit = searched. Both lit
 * searches both; the last lit side stays on, so a search never looks nowhere.
 */
function SearchScopeToggles({ fr, sourceLanguage, targetLanguage }: {
  fr: FindReplace
  sourceLanguage: string
  targetLanguage: string
}) {
  const { searchSource: source, searchTarget: target } = fr.search
  return (
    <span className="flex items-center" role="group" aria-label="Search in">
      <IconToggle pressed={source} className={CODE_TOGGLE}
        onToggle={() => { if (!source || target) fr.onSearchChange({ searchSource: !source }) }}
        label={sideLabel('source', sourceLanguage, source, target)} testId="segment-search-source">
        <LanguageCode code={shownCode(sourceLanguage, targetLanguage)} className="text-[10px] font-semibold" />
      </IconToggle>
      <IconToggle pressed={target} className={CODE_TOGGLE}
        onToggle={() => { if (!target || source) fr.onSearchChange({ searchTarget: !target }) }}
        label={sideLabel('translation', targetLanguage, target, source)} testId="segment-search-target">
        <LanguageCode code={shownCode(targetLanguage, sourceLanguage)} className="text-[10px] font-semibold" />
      </IconToggle>
      <VerticalDivider className="h-3 mx-0.5" />
    </span>
  )
}

/**
 * The toggles inside the Find field: Search in (the job's language codes),
 * then Aa (match case) and .* (regex).
 */
export function FindFieldToggles({ fr, sourceLanguage, targetLanguage }: {
  fr: FindReplace
  sourceLanguage: string
  targetLanguage: string
}) {
  const { caseSensitive, useRegex } = fr.search
  return (
    <span className="flex items-center">
      <SearchScopeToggles fr={fr} sourceLanguage={sourceLanguage} targetLanguage={targetLanguage} />
      <IconToggle pressed={caseSensitive} className={IN_FIELD}
        onToggle={() => fr.onSearchChange({ caseSensitive: !caseSensitive })} label="Match case" testId="segment-search-case">
        <CaseSensitive className="size-3.5" />
      </IconToggle>
      <IconToggle pressed={useRegex} className={IN_FIELD}
        onToggle={() => fr.onSearchChange({ useRegex: !useRegex })} label={REGEX_TOGGLE_LABEL} testId="segment-search-regex">
        <Regex className="size-3.5" />
      </IconToggle>
    </span>
  )
}

/** Include locked as a lock that opens and closes. */
export function LockToggle({ fr }: { fr: FindReplace }) {
  // Only an owner or admin may replace in a locked segment; others are told so.
  const label = fr.readOnly || fr.canReplaceLocked
    ? 'Include locked'
    : 'Include locked (only an owner or admin can replace in them)'
  return (
    <IconToggle pressed={fr.includeLocked} onToggle={() => fr.toggleFlag('includeLocked')} label={label} testId="find-include-locked"
      variant="outline" size="icon-sm">
      {fr.includeLocked ? <LockOpen className="size-3.5" /> : <Lock className="size-3.5" />}
    </IconToggle>
  )
}

/** "In selection", shown while there is one (or while it is ticked). */
export function InSelectionCheck({ fr }: { fr: FindReplace }) {
  if (!fr.showInSelection) return null
  return (
    <CheckboxField size="compact" label={`In selection (${fr.selectedCount})`} data-testid="find-in-selection" {...fr.flag('inSelection')} />
  )
}

/**
 * The Find field. `toggles` puts controls inside its right end: the
 * language codes, Aa and .*.
 */
export function FindInput({ fr, inputRef, toggles, className = 'w-56' }: {
  fr: FindReplace
  inputRef?: Ref<HTMLInputElement>
  toggles: ReactNode
  className?: string
}) {
  const invalid = !!fr.regexError || (fr.searchState === 'invalid' && fr.findDraft === fr.search.searchText)
  return (
    <Hint label={invalid ? 'Invalid regular expression' : undefined}>
      <Input
        ref={inputRef}
        value={fr.findDraft}
        onChange={e => fr.setFindDraft(e.target.value)}
        onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); fr.onFindEnter() } }}
        onBlur={fr.commitFind}
        onClear={fr.clearFind}
        placeholder="Find..."
        aria-invalid={invalid}
        className={cn('h-7', className)}
        inputClassName="text-xs"
        data-testid="segment-search"
        icon={<Search className="size-3.5" />}
        action={toggles}
      />
    </Hint>
  )
}

export function ReplaceInput({ fr, inputRef, className = 'w-56' }: {
  fr: FindReplace
  inputRef?: RefObject<HTMLInputElement | null>
  className?: string
}) {
  if (fr.readOnly) return null
  return (
    <Input
      {...fr.replaceField}
      ref={el => {
        fr.replaceField.ref(el)
        if (inputRef) inputRef.current = el
      }}
      placeholder="Replace..."
      className={cn('h-7', className)}
      inputClassName="text-xs"
      onKeyDown={e => { if (e.key === 'Enter' && fr.currentIdx >= 0) { e.preventDefault(); void fr.doReplace() } }}
      data-testid="replace-input"
    />
  )
}

/** Find, Find All, Replace, Replace all as text buttons. */
export function FindTextButtons({ fr }: { fr: FindReplace }) {
  const off = fr.busy || fr.replaceOff
  const hinted = (button: ReactElement) => fr.replaceOff ? (
    <Tooltip>
      <TooltipTrigger render={<span className="inline-flex" />}>{button}</TooltipTrigger>
      <TooltipContent className="max-w-xs">{fr.replaceOffHint}</TooltipContent>
    </Tooltip>
  ) : button
  return (
    <>
      {hinted(<Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => void fr.doFindNext()} disabled={off}>Find</Button>)}
      {hinted(<Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => void fr.doFindAll()} disabled={off}>Find All</Button>)}
      {!fr.readOnly && hinted(
        <Button variant="outline" size="sm" className="h-7 text-xs" onClick={() => void fr.doReplace()} disabled={off || fr.isSubmitting || fr.currentIdx < 0}>Replace</Button>)}
      {!fr.readOnly && hinted(
        <Button size="sm" className="h-7 text-xs" onClick={() => void fr.doReplaceAll()} disabled={off || fr.isSubmitting}>Replace all</Button>)}
    </>
  )
}

/** Puts the last Replace all back, while there is one to undo. A regex or
 *  source-only search does not turn it off: it replaces nothing. */
export function UndoReplaceAllButton({ fr }: { fr: FindReplace }) {
  if (fr.readOnly || !fr.onUndoReplaceAll || fr.undoCount === 0) return null
  const undo = fr.onUndoReplaceAll
  return (
    <Button variant="outline" size="sm" className="h-7 text-xs" startIcon={<Undo2 />}
      onClick={() => void undo()} disabled={fr.busy} data-testid="find-undo-replace-all">
      Undo last Replace all ({count(fr.undoCount, 'segment')})
    </Button>
  )
}

/** "3/12" or "12 matches", once Find has run. */
export function MatchLabel({ fr }: { fr: FindReplace }) {
  if (!fr.positionLabel) return null
  return (
    <span className="text-[11px] text-primary bg-primary/10 px-1.5 py-0.5 rounded tabular-nums" data-testid="match-count">
      {fr.positionLabel}
    </span>
  )
}

/** The sort as a menu of `options`; `trigger` is the element that opens it. */
export function SortMenu({ sort, options, onSortChange, trigger }: {
  sort: SegmentSort
  options: SortOption[]
  onSortChange: (sort: SegmentSort) => void
  trigger: ReactElement
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={trigger} />
      <DropdownMenuContent align="start" className="min-w-40">
        <DropdownMenuGroup>
          <DropdownMenuLabel>Sort segments</DropdownMenuLabel>
          {options.map(o => (
            <DropdownMenuItem key={o.value} onClick={() => onSortChange(o.value)} className="py-1.5 text-xs" data-testid={`segment-sort-option-${o.value}`}>
              <Check className={cn('size-3.5', o.value === sort ? 'opacity-100' : 'opacity-0')} />
              {o.label}
            </DropdownMenuItem>
          ))}
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export interface FilterProps {
  /** The editor: one job, or the files opened together. */
  editorId: EditorId
  filters: SegmentFilters
  /** Changes these filters; the others stay as they are. */
  onChange: (patch: Partial<SegmentFilters>) => void
  statusCounts?: Record<string, number>
  commentCountsUnavailable?: boolean
  qaReportUnavailable?: boolean
}

/**
 * The icon button that opens the filters the pills do not cover. A count marks how many of them are set.
 */
export function MoreFiltersButton({ f }: { f: FilterProps }) {
  const count = activeFilterGroups({ ...f.filters, statuses: [], origins: [], qaFilters: [], hasComments: false, hasNotes: false })
  return (
    <Popover>
      <Tooltip>
        <TooltipTrigger render={
          <PopoverTrigger render={
            // The size and corners of the editor's view buttons (¶ and the others).
            <Button variant="outline" size="icon-toolbar" aria-label="More filters"
              className="relative" data-testid="segment-filter-toggle" />
          } />
        }>
          <ListFilter className="size-3.5" />
          {count > 0 && (
            <Badge variant="count-primary" pinned className="tabular-nums" data-testid="segment-filter-count">
              {count}
            </Badge>
          )}
        </TooltipTrigger>
        <TooltipContent>More filters</TooltipContent>
      </Tooltip>
      <PopoverContent align="start" size="compact" className="w-[44rem]">
        <PopoverTitle className="sr-only">More filters</PopoverTitle>
        <SegmentFilterPanel
          editorId={f.editorId}
          filters={f.filters}
          onChange={f.onChange}
        />
      </PopoverContent>
    </Popover>
  )
}

/** "12 / 240" and Clear filters, while filters (the search among them) are on: `count` of them. */
export function FilterCount({ count, searchState, filteredCount, totalCount, onClear }: {
  count: number
  searchState: EditorSearchState
  filteredCount: number
  totalCount: number
  onClear: () => void
}) {
  if (count === 0) return null
  return (
    <div className="flex items-center gap-1">
      <Badge variant="outline" className="text-[10px] h-5 px-1.5">
        {searchState === 'pending' ? 'Searching…' : searchState === 'failed' ? 'Search failed' : `${filteredCount} / ${totalCount}`}
      </Badge>
      <ClearFiltersButton count={count} onClear={onClear} testId="segment-filter-clear" />
    </div>
  )
}
