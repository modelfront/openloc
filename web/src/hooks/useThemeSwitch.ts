import { useCallback } from 'react'
import { flushSync } from 'react-dom'
import { useTheme } from 'next-themes'

export type ThemeChoice = 'light' | 'dark' | 'system'

const reducedMotion = () =>
  window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false

/**
 * next-themes' useTheme, with a setTheme that crossfades the whole page
 * between the old and the new colors (View Transitions API).
 *
 * flushSync renders the change, and runs the effects that set the `dark`
 * class (next-themes) and the palette variables (PaletteProvider), before the
 * browser takes the "new" snapshot. Browsers without view transitions, and
 * users who ask for reduced motion, get an instant switch.
 */
export function useThemeSwitch() {
  const { theme, setTheme } = useTheme()

  const switchTheme = useCallback((next: ThemeChoice) => {
    const apply = () => flushSync(() => setTheme(next))
    if (!document.startViewTransition || reducedMotion()) {
      apply()
      return
    }
    document.startViewTransition(apply)
  }, [setTheme])

  return { theme, setTheme: switchTheme }
}
