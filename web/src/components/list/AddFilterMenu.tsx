// The "add a filter" button for a bar whose chips show only filters in use.
// One popover, two steps: the list of filters not on the bar, then — right
// away, in the same popover — the picked filter's options. Choosing an option
// sets the filter, which is what puts its chip on the bar; closing without one
// adds nothing. The options are the same render function the filter's
// FilterChip uses, so the two always offer the same choices.
//
// A filter that takes several values passes every filter with `active` set on
// the ones in use: the list leaves those out, but a menu open on a filter stays
// on it after the first pick, so more values can be ticked. The button shows
// only while some filter is not in use, or while its menu is open.

import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ChevronLeft, ListFilter } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { FILTER_CHIP_HEIGHT, FILTER_CHIP_IDLE_FRAME, FilterOption, FilterOptions } from './FilterChip'
import { Hint } from '@/components/ui/tooltip'

export interface AddableFilter {
  key: string
  label: string
  /** The filter's option rows; call `close` after a pick. */
  options: (close: () => void) => ReactNode
  /** False for a short fixed list, as on its FilterChip. */
  searchable?: boolean
  /** In use, so its chip is on the bar: not listed, but an open menu stays on it. */
  active?: boolean
}

export function AddFilterMenu({ filters, testId, size = 'sm' }: {
  filters: AddableFilter[]
  testId: string
  /** `md` matches FilterChip's `md` (h-input), for a bar of md chips. */
  size?: 'sm' | 'md'
}) {
  const [open, setOpen] = useState(false)
  const [pickedKey, setPickedKey] = useState<string | null>(null)
  const optionsRef = useRef<HTMLDivElement>(null)
  const picked = filters.find(f => f.key === pickedKey)
  const listed = filters.filter(f => !f.active)
  const onOpenChange = (next: boolean) => {
    setOpen(next)
    // Every opening starts at the list of filters.
    if (!next) setPickedKey(null)
  }
  // A list with a search box focuses the box; a short list its first option,
  // so the keyboard stays in the popover when the filter list unmounts.
  useEffect(() => {
    if (!pickedKey) return
    const first = optionsRef.current?.querySelector<HTMLElement>('input, button')
    first?.focus()
  }, [pickedKey])

  if (!open && listed.length === 0) return null
  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      {/* Drawn as an idle FilterChip, not a Button, so it matches the chips
          beside it. Square: md is h-input wide; sm is the chip's padding on all
          sides of a 16px icon, standing in for the chip's 16px line of text. */}
      <Hint label="Add a filter">
        <PopoverTrigger
          className={`inline-flex shrink-0 items-center justify-center ${size === 'md' ? 'size-input' : `${FILTER_CHIP_HEIGHT.sm} px-1`} ${FILTER_CHIP_IDLE_FRAME}`}
          aria-label="Add a filter"
          data-testid={testId}
        >
          <ListFilter className={size === 'md' ? 'size-3.5' : 'size-4'} />
        </PopoverTrigger>
      </Hint>
      <PopoverContent className="w-56 p-1 max-h-72 overflow-y-auto" align="start" data-testid={`${testId}-popup`}>
        {picked ? (
          <>
            <div className="flex items-center gap-1 px-1 pt-0.5 pb-1 text-xs font-medium text-gray-500 dark:text-gray-400">
              <Button
                variant="ghost"
                size="icon-xs"
                className="size-5"
                onClick={() => setPickedKey(null)}
                aria-label="Back to the filter list"
                tooltip="Back to the filter list"
                data-testid={`${testId}-back`}
              >
                <ChevronLeft />
              </Button>
              {picked.label}
            </div>
            {/* contents: the rows stay items of the popover's column, spaced as in a chip's popover. */}
            <div ref={optionsRef} className="contents">
              <FilterOptions searchable={picked.searchable} testId={`${testId}-search`}>{picked.options(() => onOpenChange(false))}</FilterOptions>
            </div>
          </>
        ) : (
          listed.map(f => (
            <FilterOption key={f.key} selected={false} onClick={() => setPickedKey(f.key)} data-testid={`${testId}-option-${f.key}`}>
              {f.label}
            </FilterOption>
          ))
        )}
      </PopoverContent>
    </Popover>
  )
}
