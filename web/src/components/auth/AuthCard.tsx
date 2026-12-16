import type { ReactNode } from 'react'
import { LogOut } from 'lucide-react'
import { logout } from '@/api'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

/**
 * The page around a sign-in card: the page colour, the card centred across it,
 * starting the same distance from the top on every page, however tall the
 * card is.
 * For the pages a person sees outside the app's shell (sign-in, links from
 * emails, the org picker). Several children stack under each other; a
 * `header` runs across the top of the screen, and a `footer` sits at the
 * bottom, under them. `start="high"` starts them higher, for a page with
 * lines above its card.
 */
export function AuthScreen({ children, header, footer, start = 'default' }: { children: ReactNode; header?: ReactNode; footer?: ReactNode; start?: 'default' | 'high' }) {
  return (
    <div className="min-h-screen bg-background flex flex-col">
      {header}
      <div className={cn('flex flex-1 flex-col items-center gap-6 p-4 max-md:pt-4', start === 'high' ? 'pt-[6vh]' : 'pt-[12vh]')}>{children}</div>
      {footer}
    </div>
  )
}

/**
 * A sign-in card: its own heading (no PageHeader outside the shell), a muted
 * line under it (no single word alone on its last line), then the body; with
 * no subtitle the body starts the same distance below the heading. With an
 * icon it is a centered notice: the icon on a disc, above a smaller heading.
 * `width="wide"` is 416px instead of 384, for a card with a list to read,
 * such as the trial page's.
 */
export function AuthCard({ title, subtitle, icon, iconTone = 'grey', width = 'default', children }: { title: string; subtitle?: ReactNode; icon?: ReactNode; iconTone?: 'grey' | 'amber'; width?: 'default' | 'wide'; children?: ReactNode }) {
  return (
    <div className={cn('bg-card rounded-lg shadow-sm border border-gray-200 dark:border-gray-800 p-8 w-full', width === 'wide' ? 'max-w-104' : 'max-w-sm', icon && 'text-center')}>
      {icon && (
        <span className={cn('flex size-12 items-center justify-center mx-auto mb-4 rounded-full [&_svg]:size-6', iconTone === 'amber'
          ? 'bg-amber-100 dark:bg-amber-900/30 text-amber-600 dark:text-amber-400'
          : 'bg-muted text-muted-foreground')}>
          {icon}
        </span>
      )}
      <h1 className={cn('text-gray-900 dark:text-gray-100', icon ? 'text-xl font-normal' : 'text-2xl font-normal', icon ? 'mb-2' : subtitle ? 'mb-2' : 'mb-6')}>{title}</h1>
      {subtitle && <p className={cn('text-sm text-pretty text-gray-500 dark:text-gray-400', children && 'mb-6')}>{subtitle}</p>}
      {children}
    </div>
  )
}

/** The quiet "Sign out" under a card, for a page that holds a person until a step is done. `label` says what signing out is for; `size="xs"` fits a header. */
export function SignOutButton({ label = 'Sign out', size = 'sm', className }: { label?: string; size?: 'sm' | 'xs'; className?: string }) {
  return (
    <div className={cn('flex justify-center', className)}>
      <Button
        type="button" variant="ghost" size={size} onClick={() => logout()} startIcon={<LogOut />}
        className="text-gray-500 dark:text-gray-400 hover:text-gray-900 dark:hover:text-gray-100"
      >
        {label}
      </Button>
    </div>
  )
}
