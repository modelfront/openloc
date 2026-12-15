import { useRef, useState, type ReactNode } from 'react'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { cn } from '@/lib/utils'

/**
 * Whether an element's text is cut short by its ellipsis: sideways on one
 * line, below the last line when it wraps to several. One line checks the
 * width alone, so a glyph a pixel taller than the line never counts. Measured
 * when the element is reached (`measure` on mouse enter and focus), not on
 * every render: the size depends on the container, which nothing here observes.
 */
export function useClipped<T extends HTMLElement = HTMLSpanElement>(lines: 1 | 2 = 1) {
  const ref = useRef<T>(null)
  const [clipped, setClipped] = useState(false)
  const measure = () => {
    const el = ref.current
    setClipped(!!el && (lines > 1 ? el.scrollHeight > el.clientHeight : el.scrollWidth > el.clientWidth))
  }
  return { ref, clipped, measure }
}

/**
 * Text that truncates to the width it has and shows the full text in a
 * tooltip, only while the ellipsis hides something.
 */
export function TruncatedText({
  children, className, focusable = false, lines = 1,
}: {
  children: ReactNode
  /** Classes for the text; it already truncates. */
  className?: string
  /**
   * How many lines the text may wrap to before the ellipsis: one by default,
   * two where a list row gives a long name room.
   */
  lines?: 1 | 2
  /**
   * Make the text a tab stop, so the full text is reachable by keyboard. Leave
   * off inside a control that takes focus itself (a button, an option row).
   */
  focusable?: boolean
}) {
  const { ref, clipped, measure } = useClipped(lines)
  return (
    <TooltipProvider delay={200}>
      <Tooltip>
        <TooltipTrigger
          render={
            <span
              ref={ref}
              tabIndex={focusable ? 0 : undefined}
              className={cn(lines === 2 ? 'line-clamp-2 break-words' : 'truncate', 'outline-none', focusable && 'focus-visible:underline', className)}
              onMouseEnter={measure}
              onFocus={measure}
            />
          }
        >
          {children}
        </TooltipTrigger>
        {clipped && <TooltipContent className="max-w-md break-all">{children}</TooltipContent>}
      </Tooltip>
    </TooltipProvider>
  )
}
