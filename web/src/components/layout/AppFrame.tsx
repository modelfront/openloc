import type { ReactNode } from 'react'
import { PaletteProvider } from '@/components/PaletteProvider'
import { appShellClass } from './shell-styles'

/**
 * The signed-in window, in the app and in a customer's portal: the session's
 * banners on top, across the whole width and over the nav rail too, then the
 * rail and the page side by side. A banner goes in `banners`, never inside
 * `children`, where it would be only as wide as the page beside the rail.
 */
export function AppFrame({ banners, children, 'data-testid': testId }: {
  banners?: ReactNode
  children: ReactNode
  'data-testid'?: string
}) {
  return (
    <div className={`${appShellClass} flex-col`} data-testid={testId}>
      {/* Applies the user's saved palette. Inside the signed-in shell, so it
          never fetches appearance while logged out (see PaletteProvider). */}
      <PaletteProvider />
      {banners}
      <div className="flex-1 flex min-h-0">{children}</div>
    </div>
  )
}
