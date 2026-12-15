import type { MouseEvent, ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { DeleteButton } from '@/components/ui/delete-button'
import { DuplicateButton } from '@/components/ui/duplicate-button'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { hoverActionClass, type HoverActionIntent } from '@/components/list/hover-action'

/**
 * An icon action at the end of a table or list row (Export, Resend),
 * named by its tooltip and aria-label. The click stays on the button: it does
 * not open the row. It is muted grey; `intent` picks the hover colour (muted by default). While
 * disabled with a `disabledReason`, the reason is the tooltip instead of the
 * label. Needs a TooltipProvider above the list.
 */
export function RowAction({ label, onClick, disabled, disabledReason, loading, intent = 'muted', testId, children }: {
  label: string; onClick: () => void; disabled?: boolean; disabledReason?: string; loading?: boolean
  intent?: HoverActionIntent; testId: string; children: ReactNode
}) {
  // As Button's own disabledReason: focusable while disabled, reason shown at
  // once. Done here, not through Button's prop, because its tooltip would take
  // the render slot, and one tree keeps the button mounted across the switch.
  const explain = !!disabled && !!disabledReason && !loading
  return (
    <Tooltip>
      <TooltipTrigger delay={explain ? 0 : undefined} render={
        <Button variant="ghost" size="icon" aria-label={label} disabled={disabled} loading={loading}
          focusableWhenDisabled={explain} className={hoverActionClass(intent)} data-testid={testId}
          onClick={(e: MouseEvent) => { e.stopPropagation(); onClick() }} />
      }>
        {children}
      </TooltipTrigger>
      <TooltipContent>{explain ? disabledReason : label}</TooltipContent>
    </Tooltip>
  )
}

/**
 * The empty place of an action a row does not have, so the row's other icons
 * stay in the same column as on the rows that have it.
 */
export function RowActionSlot() {
  return <span className="size-8 shrink-0" aria-hidden="true" />
}

/** The row's Duplicate: a DuplicateButton with a "Duplicate" tooltip that does not open the row. */
export function RowDuplicateAction({ onClick, disabled, testId }: {
  onClick: () => void; disabled?: boolean; testId: string
}) {
  return (
    <Tooltip>
      <TooltipTrigger render={
        <DuplicateButton disabled={disabled} data-testid={testId}
          onClick={e => { e.stopPropagation(); onClick() }} />
      } />
      <TooltipContent>Duplicate</TooltipContent>
    </Tooltip>
  )
}

/**
 * The row's trailing delete: a DeleteButton with a tooltip ("Delete" unless
 * named) that does not open the row. While disabled with a `disabledReason`,
 * the reason is the tooltip instead.
 */
export function RowDeleteAction({ label, tooltip = 'Delete', onClick, disabled, disabledReason, testId }: {
  /** The aria-label, naming what goes: "Delete Default". */
  label: string
  /** The verb when the action is not a delete, such as "Uninstall". */
  tooltip?: string
  onClick: () => void; disabled?: boolean; disabledReason?: string; testId: string
}) {
  const click = (e: MouseEvent) => { e.stopPropagation(); onClick() }
  if (disabled && disabledReason) {
    return <DeleteButton aria-label={label} disabled disabledReason={disabledReason} data-testid={testId} onClick={click} />
  }
  return (
    <Tooltip>
      <TooltipTrigger render={
        <DeleteButton aria-label={label} disabled={disabled} data-testid={testId} onClick={click} />
      } />
      <TooltipContent>{tooltip}</TooltipContent>
    </Tooltip>
  )
}
