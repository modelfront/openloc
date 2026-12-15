import type { ReactNode } from 'react'
import { ThemeProvider } from 'next-themes'
import { useEventTheme } from '@/hooks/useAppearance'

/** next-themes for the whole app. While an event theme is on, its mode is
 *  forced, so the `dark` class matches its colors whatever the theme setting. */
export function AppThemeProvider({ children }: { children: ReactNode }) {
  const event = useEventTheme()
  return (
    <ThemeProvider
      attribute="class"
      defaultTheme="system"
      storageKey="openloc-theme"
      disableTransitionOnChange
      forcedTheme={event?.mode}
    >
      {children}
    </ThemeProvider>
  )
}
