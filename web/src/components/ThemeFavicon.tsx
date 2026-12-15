import { useEffect } from 'react'
import { useShownMode } from '@/hooks/useShownMode'

/** Follow the mode on screen, including an explicit override of the OS and an
 *  event theme's own mode. */
export function ThemeFavicon() {
  const mode = useShownMode()
  useEffect(() => {
    if (!mode) return
    const icon = document.querySelector<HTMLLinkElement>('link[data-theme-favicon]')
    if (icon) icon.href = mode === 'dark' ? '/favicon-dark.svg' : '/favicon.svg'
  }, [mode])
  return null
}
