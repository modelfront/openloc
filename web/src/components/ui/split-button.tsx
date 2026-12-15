// SplitButton — one main action and, joined to its right edge, a chevron that
// opens a menu of related actions (the CAT editor's Run QA, with Download QA
// report behind the chevron). The two parts read as one control: shared outer
// corners, no corner and no double border where they meet.
//
// The menu items are the caller's `DropdownMenuItem`s; with none, the main
// part stands alone. When `disabled` with a `disabledReason`, both parts are
// off and both show the reason on hover.

import type { ReactNode } from 'react'
import { ChevronDown } from 'lucide-react'

import { Button } from './button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuTrigger } from './dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from './tooltip'

type SplitButtonSize = 'xs' | 'sm' | 'default'

// The chevron is the square icon size of the same height as the main part.
const CHEVRON_SIZE = { xs: 'icon-xs', sm: 'icon-sm', default: 'icon' } as const satisfies Record<SplitButtonSize, string>

// Joins the parts: square inner corners, one border between them. The
// focused part sits above its neighbour so its whole ring shows.
const GROUP_CLASS =
  'inline-flex w-fit items-stretch [&>*]:focus-visible:relative [&>*]:focus-visible:z-10 [&>*:not(:first-child)]:rounded-l-none [&>*:not(:first-child)]:border-l-0 [&>*:not(:last-child)]:rounded-r-none'

interface Props {
  /** The main part's text. */
  label: ReactNode
  /** A decorative icon before the main part's text. */
  startIcon?: ReactNode
  onClick: () => void
  /** The main action is running: a spinner in the main part, the chevron off. */
  loading?: boolean
  /** The main part's tooltip while it can be used. */
  tooltip?: string
  /** Both parts are off. */
  disabled?: boolean
  /** Why both parts are off; shown on hover and focus of either part. */
  disabledReason?: string
  /** The chevron's accessible name and tooltip ("More QA actions"). */
  menuLabel: string
  /** An action from the menu is running: a spinner replaces the chevron. */
  menuBusy?: boolean
  /** The menu's `DropdownMenuItem`s; none (false, null) leaves no chevron. */
  children?: ReactNode
  /** Names the pair for screen readers. */
  groupLabel?: string
  size?: SplitButtonSize
  variant?: 'outline' | 'default'
  /** Extra classes on the menu, for a width. */
  menuClassName?: string
  testId?: string
  menuTestId?: string
}

export function SplitButton({
  label,
  startIcon,
  onClick,
  loading = false,
  tooltip,
  disabled = false,
  disabledReason,
  menuLabel,
  menuBusy = false,
  children,
  groupLabel,
  size = 'sm',
  variant = 'outline',
  menuClassName,
  testId,
  menuTestId,
}: Props) {
  const main = (
    <Button
      data-testid={testId}
      variant={variant}
      size={size}
      disabled={disabled}
      disabledReason={disabledReason}
      startIcon={startIcon}
      loading={loading}
      onClick={onClick}
    >
      {label}
    </Button>
  )
  const chevron = (
    <Button
      data-testid={menuTestId}
      variant={variant}
      size={CHEVRON_SIZE[size]}
      disabled={disabled || loading}
      disabledReason={disabledReason}
      loading={menuBusy}
      aria-label={menuLabel}
    >
      <ChevronDown />
    </Button>
  )

  return (
    <div role="group" aria-label={groupLabel} data-slot="button-group" className={GROUP_CLASS}>
      {disabled || !tooltip ? main : (
        <Tooltip>
          <TooltipTrigger render={main} />
          <TooltipContent>{tooltip}</TooltipContent>
        </Tooltip>
      )}
      {children == null || children === false ? null : disabled || loading || menuBusy ? chevron : (
        <DropdownMenu>
          <Tooltip>
            <DropdownMenuTrigger render={<TooltipTrigger render={chevron} />} />
            <TooltipContent>{menuLabel}</TooltipContent>
          </Tooltip>
          <DropdownMenuContent className={menuClassName}>{children}</DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  )
}
