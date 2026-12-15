import { ChevronLeft, ChevronUp } from 'lucide-react'
import type { PanelResize } from '@/hooks/usePanelResize'
import { cn } from '@/lib/utils'
import { Hint } from '@/components/ui/tooltip'

/**
 * The labelled tab a closed panel leaves where it was: click it to open the
 * panel, or drag it to pull the panel out at the size you want (the
 * `reopenDragProps` of the panel's `usePanelResize`). `edge` is the hook's:
 * `left` is a tab down the side of a right-hand panel (the CAT editor's
 * Resources), `top` a bar under the content for a bottom panel (the document
 * preview). It shows the same grab line as the open panel's
 * `PanelResizeHandle`, on the edge the drag starts from.
 *
 * `onClick` fires for a press with no movement too; read the hook's
 * `wasDragged()` there to tell a click from the tail of a drag.
 */
export function PanelLauncher({ label, edge, resize, onClick, tooltip, className, ...props }: {
  label: string
  edge: 'left' | 'top'
  resize: Pick<PanelResize, 'reopenDragProps' | 'isResizing'>
  onClick: () => void
  /** Hover hint: what a click and a drag do. */
  tooltip: string
  className?: string
  'data-testid'?: string
  'data-guide'?: string
}) {
  const side = edge === 'left'
  const Icon = side ? ChevronLeft : ChevronUp
  return (
    <Hint label={tooltip}>
      {/* eslint-disable-next-line no-restricted-syntax -- panel launcher, not an action button */}
      <button
        type="button"
        onClick={onClick}
        {...resize.reopenDragProps}
        {...props}
        className={cn(
          'group relative flex items-center justify-center gap-2 rounded-lg border border-gray-200 dark:border-gray-800 bg-card text-gray-500 hover:text-gray-900 dark:hover:text-gray-100 hover:bg-gray-50 dark:hover:bg-gray-800 transition-colors',
          side ? 'ml-2 self-stretch flex-col px-1.5 cursor-col-resize' : 'mt-2 h-7 shrink-0 px-3 cursor-row-resize',
          className,
        )}
      >
        <span
          aria-hidden
          className={cn(
            'absolute rounded-full transition-colors group-hover:bg-primary group-focus-visible:bg-primary',
            side ? '-left-1 inset-y-0 w-0.5' : '-top-1 inset-x-0 h-0.5',
            resize.isResizing && 'bg-primary',
          )}
        />
        <Icon className="size-4" />
        <span className={cn('text-[10px] font-medium uppercase tracking-wider', side && '[writing-mode:vertical-rl] rotate-180')}>
          {label}
        </span>
      </button>
    </Hint>
  )
}
