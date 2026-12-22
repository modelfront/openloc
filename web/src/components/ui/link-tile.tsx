import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Check } from 'lucide-react'
import { cn } from '@/lib/utils'
import { NEW_TAB_ATTRS } from '@/lib/new-tab'

/**
 * A large link: an icon, a title and a line on what it opens. For a short row
 * of big choices that leave the page (the AI apps and the API on the Portal
 * page). `to` is a page of the app, `href` a page elsewhere; it opens in a new
 * tab unless `newTab` is false. `centered` stacks it in the middle, for a row
 * of logos. `size="small"` is a short card with no icon, for a row of places
 * to go (the hosting regions on the sign-in pages); `current` marks the place
 * the person is on with a dark border and a check, and is not a link.
 */
export function LinkTile({ to, href, icon, title, hint, centered = false, size = 'default', current = false, newTab = true, 'data-testid': testId }: {
  to?: string
  href?: string
  icon?: ReactNode
  title: string
  hint?: string
  centered?: boolean
  size?: 'default' | 'small'
  current?: boolean
  newTab?: boolean
  'data-testid'?: string
}) {
  const small = size === 'small'
  const className = cn(
    'relative flex flex-col border bg-card text-foreground no-underline transition-colors',
    small ? 'min-w-40 gap-0.5 rounded-lg py-2 pr-8 pl-3 text-left' : 'h-36 gap-2 rounded-xl p-5',
    centered ? 'items-center justify-center text-center' : 'justify-center',
    current
      ? 'border-foreground ring-1 ring-foreground'
      : 'hover:bg-muted focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50',
  )
  const body = (
    <>
      {icon}
      <span className="text-sm font-semibold">{title}</span>
      {hint && <span className={cn('text-muted-foreground', small ? 'text-xs' : 'text-sm')}>{hint}</span>}
      {current && <Check className="absolute top-2 right-2 size-4" aria-hidden />}
    </>
  )
  if (current) return <div aria-current="true" className={className} data-testid={testId}>{body}</div>
  const tab = newTab ? NEW_TAB_ATTRS : {}
  return to !== undefined
    ? <Link to={to} {...tab} className={className} data-testid={testId}>{body}</Link>
    : <a href={href} {...tab} className={className} data-testid={testId}>{body}</a>
}

/** The square behind a tile's lucide icon; `tinted` in the link colour. */
export function LinkTileIcon({ tinted = false, children }: { tinted?: boolean; children: ReactNode }) {
  return (
    <span className={cn(
      'flex size-11 items-center justify-center rounded-lg [&_svg]:size-5',
      tinted ? 'bg-primary/10 text-primary' : 'bg-muted text-muted-foreground',
    )}>
      {children}
    </span>
  )
}
