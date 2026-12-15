// TimeInput — a time field with a dropdown of every `step` minutes. The value
// is always "HH:mm" (24-hour); the field and the list write it on the app's
// clock ("17:30" or "5:30 PM", lib/datetime-format), so a time picked here
// reads like the times shown elsewhere. Typing filters the list ("17" → 17:00,
// 17:15, …; "9", "930" and "5p" work too) and a typed time commits as soon as
// it is complete, or on Enter / blur for short forms like "9" or "1730".
// Opening the field with its own value in it shows the whole list, scrolled to
// that time.
//
// Base UI's Autocomplete: free text plus a filtered, keyboard-navigable list.

import { useMemo, useRef, useState } from 'react'
import { Autocomplete } from '@base-ui/react/autocomplete'
import { CheckIcon } from 'lucide-react'

import { cn } from '@/lib/utils'
import { Input } from './input'
import { isCompleteTime, matchesTime, pad, parseTime, timeSlots } from '@/lib/time-of-day'
import { displayClockTime, uses12HourClock } from '@/lib/datetime-format'

interface Props {
  /** "HH:mm", or '' for none. */
  value: string
  onChange: (time: string) => void
  /** Minutes between list entries. Default 15. */
  step?: number
  /** Where the list opens when `value` is empty, "HH:mm". */
  anchor?: string
  className?: string
  'aria-label'?: string
}

export function TimeInput({ value, onChange, step = 15, anchor = '09:00', className, 'aria-label': ariaLabel = 'Time' }: Props) {
  // While the field has focus it shows what the user types; otherwise the value.
  const [text, setText] = useState(value)
  // Filter only once the user types: opening on "17:00" shows every time.
  const [typed, setTyped] = useState(false)
  const [focused, setFocused] = useState(false)
  const listRef = useRef<HTMLDivElement>(null)

  const slots = useMemo(() => timeSlots(step), [step])
  const twelveHour = uses12HourClock()
  // A picked item arrives as its text. The browser's own format may write it
  // in words parseTime can't read ("오후 5:30"), so the text maps back to its
  // slot. Built each render: the labels follow the app's clock, which can change.
  const slotByLabel = new Map(slots.map(slot => [displayClockTime(slot), slot]))
  const shown = focused ? text : displayClockTime(value)

  const commit = (raw: string) => {
    const t = slotByLabel.get(raw) ?? parseTime(raw)
    if (t) {
      setText(displayClockTime(t))
      if (t !== value) onChange(t)
    } else {
      setText(displayClockTime(value))
    }
  }

  const scrollToCurrent = () => {
    requestAnimationFrame(() => {
      const list = listRef.current
      if (!list) return
      const [h, m] = (value || anchor).split(':').map(Number)
      const floored = Math.floor((h * 60 + m) / step) * step
      const el = list.querySelector<HTMLElement>(`[data-time="${pad(Math.floor(floored / 60))}:${pad(floored % 60)}"]`)
      if (el) list.scrollTop = el.offsetTop - list.clientHeight / 2 + el.offsetHeight / 2
    })
  }

  return (
    <Autocomplete.Root
      items={slots}
      itemToStringValue={displayClockTime}
      value={shown}
      onValueChange={(next, details) => {
        setText(next)
        if (details.reason === 'item-press') {
          setTyped(false)
          commit(next)
          return
        }
        if (details.reason === 'input-change') {
          setTyped(true)
          // A complete time commits while typing; short forms wait for Enter or blur.
          if (isCompleteTime(next, twelveHour)) commit(next)
        }
      }}
      filter={(slot, query) => !typed || matchesTime(slot, query) || matchesLabel(slot, query)}
      openOnInputClick
      onOpenChange={(open, details) => {
        // Typing opens the list too; that open must keep filtering.
        if (!open || details.reason === 'input-change') return
        setTyped(false)
        scrollToCurrent()
      }}
    >
      <Autocomplete.Input
        render={<Input clearable={false} className={cn('w-28', className)} inputClassName="tabular-nums" />}
        aria-label={ariaLabel}
        placeholder={twelveHour ? 'h:mm AM' : 'HH:mm'}
        inputMode={twelveHour ? 'text' : 'numeric'}
        onFocus={e => {
          setText(displayClockTime(value))
          setFocused(true)
          // Select it all, so typing replaces the time instead of appending to
          // it. After the click's own caret placement, hence the frame delay.
          const input = e.currentTarget
          requestAnimationFrame(() => input.select())
        }}
        onBlur={() => {
          setFocused(false)
          setTyped(false)
          commit(text)
        }}
        onKeyDown={e => {
          if (e.key === 'Enter') commit(text)
        }}
      />
      <Autocomplete.Portal>
        <Autocomplete.Positioner sideOffset={4} align="start" className="isolate z-50">
          <Autocomplete.Popup className="w-(--anchor-width) min-w-28 rounded-lg bg-popover p-1 text-sm text-popover-foreground shadow-md ring-1 ring-foreground/10">
            <Autocomplete.Empty className="px-2 py-1.5 text-muted-foreground empty:hidden">No match</Autocomplete.Empty>
            <Autocomplete.List ref={listRef} className="max-h-56 overflow-y-auto relative">
              {(slot: string) => (
                <Autocomplete.Item
                  key={slot}
                  value={slot}
                  data-time={slot}
                  className="flex cursor-default items-center gap-2 rounded-sm px-2 py-1.5 tabular-nums outline-hidden select-none data-highlighted:bg-muted data-highlighted:text-foreground"
                >
                  {displayClockTime(slot)}
                  {slot === value && <CheckIcon className="ml-auto size-4" aria-hidden="true" />}
                </Autocomplete.Item>
              )}
            </Autocomplete.List>
          </Autocomplete.Popup>
        </Autocomplete.Positioner>
      </Autocomplete.Portal>
    </Autocomplete.Root>
  )
}

/**
 * "5p", "530p" or "5:30 pm" finds "5:30 PM": the list's own words, with
 * spaces, dots and the colon ignored, or the hour alone with AM/PM.
 */
function matchesLabel(slot: string, query: string): boolean {
  const squash = (t: string) => t.replace(/[\s.:]/g, '').toLowerCase()
  const q = squash(query)
  if (q === '') return false
  const label = squash(displayClockTime(slot))
  return label.startsWith(q) || label.replace(/^(\d{1,2})\d{2}/, '$1').startsWith(q)
}
