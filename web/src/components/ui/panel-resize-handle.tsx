import type { PanelResize } from '@/hooks/usePanelResize'
import { cn } from '@/lib/utils'
import { Hint } from '@/components/ui/tooltip'

/**
 * The in-flow drag strip between a pane and the panel `usePanelResize` sizes:
 * a thin line that lights up on hover, focus and while dragging. It follows
 * the hook's edge: a vertical strip beside a side panel, a horizontal one
 * above a bottom panel. Kept in flow (not absolute), so the neighbours share
 * what's left of the row or column.
 */
export function PanelResizeHandle({ resize, className, ...props }: {
  resize: Pick<PanelResize, 'separatorProps' | 'isResizing'>
  className?: string
  'data-testid'?: string
}) {
  const horizontal = resize.separatorProps['aria-orientation'] === 'horizontal'
  return (
    <Hint label="Drag to resize — double-click to reset">
      <div
        {...resize.separatorProps}
        {...props}
        className={cn(
          'group shrink-0 flex justify-center focus-visible:outline-none',
          horizontal ? 'h-2 flex-col cursor-row-resize' : 'w-2 cursor-col-resize',
          className,
        )}
      >
        {/* 2px at full primary: a 1px half-transparent hairline reads as
            nothing at all on either theme. */}
        <span
          className={cn(
            'rounded-full transition-colors group-hover:bg-primary group-focus-visible:bg-primary',
            horizontal ? 'h-0.5 w-full' : 'w-0.5 h-full',
            resize.isResizing && 'bg-primary',
          )}
        />
      </div>
    </Hint>
  )
}
