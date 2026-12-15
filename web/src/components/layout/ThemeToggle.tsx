import { useThemeSwitch } from '@/hooks/useThemeSwitch'
import { useAppearance, useEventTheme } from '@/hooks/useAppearance'
import { Monitor, Moon, Sun } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { headerControlHover } from './header-styles'

// The header's theme button: each click cycles light → dark → system. While an
// event theme is on, a click leaves it instead, back to the light or dark
// palette the button shows. Used by the app header, the portal and the docs
// header; `anonymous` is for the signed-out docs (see useAppearance).
export function ThemeToggle({ anonymous = false }: { anonymous?: boolean }) {
  const { theme, setTheme } = useThemeSwitch()
  const event = useEventTheme()
  const { leaveEventTheme } = useAppearance({ anonymous })

  const cycle = () => {
    if (event) leaveEventTheme()
    else if (theme === 'light') setTheme('dark')
    else if (theme === 'dark') setTheme('system')
    else setTheme('light')
  }

  const icon = theme === 'dark'
    ? <Moon className="w-4 h-4" />
    : theme === 'light'
      ? <Sun className="w-4 h-4" />
      : <Monitor className="w-4 h-4" />
  const label = theme === 'dark' ? 'Dark' : theme === 'light' ? 'Light' : 'System'

  return (
    <Button
      variant="ghost"
      size="icon-xs"
      onClick={cycle}
      className={`text-gray-500 dark:text-gray-400 ${headerControlHover}`}
      tooltip={event ? `Turn off the ${event.name} theme` : `Theme: ${label}`}
    >
      {icon}
    </Button>
  )
}
