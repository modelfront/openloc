import { cn } from '@/lib/utils'
import { useEventTheme } from '@/hooks/useAppearance'
import { useApricotO } from '@/hooks/useApricotO'
import { ApricotWordmark, THEMED_WORDMARKS } from './wordmark-themes'

const SIZES = {
  default: 'text-lg',
  large: 'text-2xl',
  hero: 'text-4xl',
} as const

/**
 * The OpenLoc wordmark in the brand display face. Renders only the text;
 * the caller wraps it in the link or heading the spot needs. An event theme
 * (Halloween, …) swaps in its own drawn version; otherwise the apricot O shows
 * while it is on.
 */
export function Wordmark({ size = 'default', className }: { size?: keyof typeof SIZES; className?: string }) {
  const apricot = useApricotO()
  const Themed = THEMED_WORDMARKS[useEventTheme()?.id ?? ''] ?? (apricot ? ApricotWordmark : undefined)
  return (
    <span className={cn('font-display font-medium tracking-[-0.01em] text-gray-900 dark:text-gray-100', SIZES[size], className)}>
      {Themed ? <Themed /> : 'OpenLoc'}
    </span>
  )
}
