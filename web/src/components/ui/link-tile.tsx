import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { cn } from '@/lib/utils'
import { NEW_TAB_ATTRS } from '@/lib/new-tab'

/**
 * A large link: an icon, a title and a line on what it opens, in a new tab.
 * For a short row of big choices that leave the page (the AI apps and the API
 * on the Portal page). `to` is a page of the app, `href` a page elsewhere.
 * `centered` stacks it in the middle, for a row of logos.
 */
export function LinkTile({ to, href, icon, title, hint, centered = false, 'data-testid': testId }: {
  to?: string
  href?: string
  icon: ReactNode
  title: string
  hint: string
  centered?: boolean
  'data-testid'?: string
}) {
  const className = cn(
    'flex h-36 flex-col gap-2 rounded-xl border bg-card p-5 text-foreground no-underline transition-colors',
    'hover:bg-muted focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50',
    centered ? 'items-center justify-center text-center' : 'justify-center',
  )
  const body = (
    <>
      {icon}
      <span className="text-sm font-semibold">{title}</span>
      <span className="text-sm text-muted-foreground">{hint}</span>
    </>
  )
  return to !== undefined
    ? <Link to={to} {...NEW_TAB_ATTRS} className={className} data-testid={testId}>{body}</Link>
    : <a href={href} {...NEW_TAB_ATTRS} className={className} data-testid={testId}>{body}</a>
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
