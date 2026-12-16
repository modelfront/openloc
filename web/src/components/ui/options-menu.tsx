// OptionsMenu — a button that opens a menu of choices: each item is an icon,
// a label and an optional one-line hint. The button is either icon + label,
// ending with a down arrow that says it opens a menu, or, among a table row's
// icon actions, an icon with a tooltip. It only shows the choices; what a
// choice does is the caller's. DownloadOptionsMenu is its download form; the
// TM browser's Import menu uses it as it is.

import { Fragment, type ComponentProps } from 'react'
import { ChevronDown, type LucideIcon } from 'lucide-react'

import { Button } from './button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from './dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from './tooltip'
import { cn } from '@/lib/utils'

export interface MenuOption<K extends string> {
  id: K
  label: string
  /** A second line under the label; leave it out when the label says enough. */
  hint?: string
  icon: LucideIcon
  disabled?: boolean
  /** A line above this option, to set it apart from the ones before it. */
  separated?: boolean
  testId?: string
}

export interface OptionsMenuProps<K extends string> {
  /** The button's icon. */
  icon: LucideIcon
  /** The button's text, and its tooltip when icon-only. */
  label: string
  options: MenuOption<K>[]
  onSelect: (id: K) => void
  disabled?: boolean
  size?: 'xs' | 'sm'
  variant?: 'outline' | 'default' | 'ghost'
  /** Text colour at rest and on hover; `muted` matches the icon actions
   *  beside it in a table row. Set both — a `color` alone loses its hover
   *  colour in dark mode. */
  color?: ComponentProps<typeof Button>['color']
  hoverColor?: ComponentProps<typeof Button>['hoverColor']
  /** An icon button with a tooltip instead of icon + label + arrow, for a
   *  table row's actions beside other icon buttons. */
  iconOnly?: boolean
  /** Names what the menu is for to screen readers ("Download Quote batch"). */
  ariaLabel?: string
  /** Marks the button as an anchor of the assistant's page guide. */
  guide?: string
  testId?: string
}

export function OptionsMenu<K extends string>({
  icon: ButtonIcon,
  label,
  options,
  onSelect,
  disabled = false,
  size = 'xs',
  variant = 'outline',
  color,
  hoverColor,
  iconOnly = false,
  ariaLabel,
  guide,
  testId,
}: OptionsMenuProps<K>) {
  const hasHints = options.some(o => o.hint)
  const button = iconOnly ? (
    <Button
      variant={variant}
      size="icon-xs"
      color={color}
      hoverColor={hoverColor}
      disabled={disabled}
      aria-label={ariaLabel ?? label}
      data-private={ariaLabel && label}
      data-guide={guide}
      data-testid={testId}
    >
      <ButtonIcon />
    </Button>
  ) : (
    <Button
      variant={variant}
      size={size}
      color={color}
      hoverColor={hoverColor}
      disabled={disabled}
      aria-label={ariaLabel}
      data-private={ariaLabel && label}
      startIcon={<ButtonIcon />}
      endIcon={<ChevronDown className="opacity-60" />}
      data-guide={guide}
      data-testid={testId}
    >
      {label}
    </Button>
  )

  return (
    <DropdownMenu>
      {iconOnly ? (
        <Tooltip>
          <DropdownMenuTrigger render={<TooltipTrigger render={button} />} />
          <TooltipContent>{label}</TooltipContent>
        </Tooltip>
      ) : (
        <DropdownMenuTrigger render={button} />
      )}
      <DropdownMenuContent className={cn(hasHints && 'min-w-64 max-w-96')}>
        {options.map(opt => {
          const Icon = opt.icon
          return (
            <Fragment key={opt.id}>
              {opt.separated && <DropdownMenuSeparator />}
              <DropdownMenuItem
                disabled={opt.disabled}
                onClick={() => onSelect(opt.id)}
                data-testid={opt.testId}
                className={cn('gap-2.5', opt.hint && 'items-start')}
              >
                <Icon className={cn('size-4 shrink-0 text-gray-400 dark:text-gray-500', opt.hint && 'mt-0.5')} />
                {opt.hint ? (
                  <span className="flex min-w-0 flex-col">
                    <span>{opt.label}</span>
                    <span className="text-xs text-gray-500 wrap-anywhere dark:text-gray-400">{opt.hint}</span>
                  </span>
                ) : (
                  <span>{opt.label}</span>
                )}
              </DropdownMenuItem>
            </Fragment>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
