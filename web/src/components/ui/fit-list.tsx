import { useRef } from 'react'
import { useFitCount } from '@/hooks/useFitCount'
import { OverflowChip } from '@/components/ui/chip-presets'
import { cn } from '@/lib/utils'

/** The width kept for the "+N" chip and its margin, in pixels. */
const CHIP_ROOM = 40

/**
 * Names on one line, comma-separated: as many as fit the width, then a "+N"
 * chip whose tooltip lists them all. The first name always shows, cut with an
 * ellipsis when even it is too wide. Re-measured when the width changes.
 */
export function FitList({ items, className, ...props }: {
  items: readonly string[]
  className?: string
  'data-testid'?: string
}) {
  const rowRef = useRef<HTMLSpanElement>(null)
  const measureRef = useRef<HTMLSpanElement>(null)
  const fit = useFitCount({
    row: rowRef, measure: measureRef, count: items.length, key: items.join('\n'),
    gap: 0, reserve: CHIP_ROOM,
  })
  const shown = Math.max(1, fit)
  const hidden = items.length - shown
  return (
    <span ref={rowRef} className={cn('relative flex min-w-0 items-center', className)} {...props}>
      {/* A hidden copy at full width, one child per name, for measuring. */}
      <span ref={measureRef} aria-hidden className="invisible absolute top-0 left-0 flex h-0 overflow-hidden whitespace-nowrap">
        {items.map((name, i) => <span key={i}>{i > 0 && ', '}{name}</span>)}
      </span>
      <span className="truncate">{items.slice(0, shown).join(', ')}</span>
      {hidden > 0 && (
        <OverflowChip
          count={hidden}
          size="small"
          className="ml-1.5 shrink-0"
          tooltip={<span className="block space-y-0.5">{items.map((name, i) => <span key={i} className="block">{name}</span>)}</span>}
        />
      )}
    </span>
  )
}
