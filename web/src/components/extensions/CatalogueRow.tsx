import type { MouseEvent, ReactNode } from 'react'
import { useNavigate } from 'react-router-dom'
import { TextLink } from '@/components/ui/text-link'
import { openRowLink } from '@/lib/row-link'
import { cn } from '@/lib/utils'
import { IntegrationIcon } from '@/components/ai/ProviderIcon'

const TILE = 'flex size-9 shrink-0 items-center justify-center rounded-lg'

/**
 * An extension's tile: the icon from `src` (the server's icon address), else
 * from `retrySrc`; while it loads and when there is none, the initial.
 */
export function ExtensionMark({ id, name, src, retrySrc }: { id: string; name: string; src?: string; retrySrc?: string }) {
  const fallback = <span className="text-xs font-semibold text-gray-500">{name.charAt(0).toUpperCase()}</span>
  const plain = 'border border-gray-200 bg-white dark:border-gray-800 dark:bg-gray-900'
  if (!src) return <span className={cn(TILE, plain)} aria-hidden>{fallback}</span>
  return <IntegrationIcon key={src} src={src} retrySrc={retrySrc} fallback={fallback} fallbackClassName={plain}
    className={cn(TILE, 'overflow-hidden')} testId={`integration-icon-${id}`} />
}

/**
 * One extension in a list: its tile, its name with chips, an optional line
 * under the name, a status column, an action column and an optional trailing
 * slot. With `to`, the name links there and a click anywhere on the row
 * follows it, in a new tab with Cmd/Ctrl held.
 */
export function CatalogueRow({ id, name, to, mark, chips, subChips, summary, status, action, trailing, muted, testId, ...data }: {
  id: string
  name: string
  /** The row's own page. */
  to?: string
  /** The tile's mark when the brand is not an extension's (a provider logo). */
  mark?: ReactNode
  /** Chips after the name: a category. */
  chips?: ReactNode
  /** Chips on their own line under the name: who vouches for the item, where it comes from. */
  subChips?: ReactNode
  /** A muted line under the name. */
  summary?: ReactNode
  /** The status chip column; empty keeps the column. */
  status?: ReactNode
  action?: ReactNode
  /** A fixed-width slot after the action (a remove icon); undefined drops it. */
  trailing?: ReactNode
  /** Greyed: an item that cannot be had here; its page still opens. */
  muted?: boolean
  testId: string
} & { [key: `data-${string}`]: string }) {
  const navigate = useNavigate()
  // A link or button inside the row handles its own click. The rest of the
  // row opens the page as its name link does: a new tab on Cmd/Ctrl+click or a middle click.
  const open = (e: MouseEvent) => {
    if (to && !e.defaultPrevented && !(e.target as Element).closest('a, button')) openRowLink(e, to, navigate)
  }
  return (
    <li className={cn('px-4 py-3', to && 'cursor-pointer hover:bg-muted', muted && 'opacity-60')} onClick={to ? open : undefined}
      onAuxClick={to ? e => { if (e.button === 1) open(e) } : undefined} data-testid={testId} {...data}>
      <div className="flex flex-wrap items-center gap-3 gap-y-1 md:flex-nowrap">
        {mark ?? <ExtensionMark id={id} name={name} />}

        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
            {to
              ? <TextLink to={to} tone="inherit" className="font-medium" data-testid={`${testId}-link`}>{name}</TextLink>
              : <span className="font-medium">{name}</span>}
            {chips}
          </div>
          {subChips && <div className="flex flex-wrap items-center gap-x-2 gap-y-1 empty:hidden" data-slot="sub-chips">{subChips}</div>}
          {summary && <p className="text-sm text-gray-500 dark:text-gray-400">{summary}</p>}
        </div>

        {/* A phone has no room for a status column: the chip drops to its own
            line under the name. */}
        <div className="order-last basis-full pl-12 md:order-none md:basis-auto md:w-28 md:shrink-0 md:pl-0 md:text-right">
          {status}
        </div>

        <div className="shrink-0 text-right md:w-36">{action}</div>

        {trailing !== undefined && <div className="flex w-9 shrink-0 justify-end" data-slot="trailing">{trailing}</div>}

      </div>

    </li>
  )
}

/** The bordered list that holds CatalogueRows. */
export function CatalogueList({ children, ...props }: { children: ReactNode } & { [key: `data-${string}`]: string }) {
  return (
    <ul className="divide-y divide-gray-100 rounded-lg border border-gray-200 dark:divide-gray-800 dark:border-gray-800" {...props}>
      {children}
    </ul>
  )
}
