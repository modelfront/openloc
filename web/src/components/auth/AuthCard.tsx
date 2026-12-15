import type { ReactNode } from 'react'
import { LogOut } from 'lucide-react'
import { logout } from '@/api'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

/**
 * The page around a sign-in card: the page colour, the card centred on it.
 * For the pages a person sees outside the app's shell (sign-in, links from
 * emails, the org picker).
 */
export function AuthScreen({ children }: { children: ReactNode }) {
  return <div className="min-h-screen bg-background flex items-center justify-center p-4">{children}</div>
}

/**
 * A sign-in card: its own heading (no PageHeader outside the shell), a muted
 * line under it (no single word alone on its last line), then the body; with
 * no subtitle the body starts the same distance below the heading. With an
 * icon it is a centered notice: the icon on a disc, above a smaller heading.
 */
export function AuthCard({ title, subtitle, icon, iconTone = 'grey', children }: { title: string; subtitle?: ReactNode; icon?: ReactNode; iconTone?: 'grey' | 'amber'; children: ReactNode }) {
  return (
    <div className={cn('bg-card rounded-lg shadow-sm border border-gray-200 dark:border-gray-800 p-8 w-full max-w-sm', icon && 'text-center')}>
      {icon && (
        <span className={cn('flex size-12 items-center justify-center mx-auto mb-4 rounded-full [&_svg]:size-6', iconTone === 'amber'
          ? 'bg-amber-100 dark:bg-amber-900/30 text-amber-600 dark:text-amber-400'
          : 'bg-muted text-muted-foreground')}>
          {icon}
        </span>
      )}
      <h1 className={cn('font-normal text-gray-900 dark:text-gray-100', icon ? 'text-xl mb-2' : subtitle ? 'text-2xl mb-1' : 'text-2xl mb-6')}>{title}</h1>
      {subtitle && <p className="text-sm text-pretty text-gray-500 dark:text-gray-400 mb-6">{subtitle}</p>}
      {children}
    </div>
  )
}

/** The quiet "Sign out" under a card, for a page that holds a person until a step is done. */
export function SignOutButton({ className }: { className?: string }) {
  return (
    <div className={cn('flex justify-center', className)}>
      <Button
        type="button" variant="ghost" size="sm" onClick={() => logout()} startIcon={<LogOut />}
        className="text-gray-500 dark:text-gray-400 hover:text-gray-900 dark:hover:text-gray-100"
      >
        Sign out
      </Button>
    </div>
  )
}
