import type { ReactNode } from 'react'

/** The part of the header where decoration icons may go: a flex item between
 *  the org switcher and the controls on the right (notifications, theme,
 *  account), so it gets only the free space between them, however long the
 *  org or user name. Anything drawn past its edges is cut off. It sits behind
 *  the controls (the header is `relative isolate`). Only faint edge pieces
 *  (cobwebs, a snow drift) go outside it, in the full-width layer
 *  (HeaderDecorations). */
export function IconZone({ children }: { children: ReactNode }) {
  return (
    <div
      aria-hidden="true"
      data-testid="header-icon-zone"
      className="@container pointer-events-none relative -z-10 mx-2 min-w-0 flex-1 self-stretch overflow-hidden"
    >
      {children}
    </div>
  )
}
