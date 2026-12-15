import { useTheme } from 'next-themes'
import type { PaletteMode } from '@/lib/palettes'

/** The mode on screen: an event theme's own mode while one is on (next-themes'
 *  `forcedTheme`, which its `resolvedTheme` ignores), else the resolved theme.
 *  Undefined until next-themes has resolved it. */
export function useShownMode(): PaletteMode | undefined {
  const { forcedTheme, resolvedTheme } = useTheme()
  const t = forcedTheme ?? resolvedTheme
  return t === 'dark' || t === 'light' ? t : undefined
}
