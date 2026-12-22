import type { UserProfile } from '@/api'
import { SignOutButton } from './AuthCard'

/**
 * Who is signed in (the email alone), with Switch account (it signs this one
 * out). Just "Sign out" for a demo visit, an operator signed in as someone, or
 * an unknown account. Its lines are items of the header's grid (`contents`):
 * the email shares the wordmark's row, the button goes under it in the second
 * column.
 */
export function SignedInAs({ me }: { me: UserProfile | undefined }) {
  if (!me || me.demo || me.impersonating) return <SignOutButton />
  return (
    <div className="contents text-xs text-gray-500 dark:text-gray-400">
      {/* px-2 is the xs button's own padding, so the email and the button text end together. */}
      <p className="col-start-2 justify-self-end wrap-anywhere px-2 text-right text-sm font-medium text-gray-900 dark:text-gray-100" data-testid="org-picker-email">{me.email}</p>
      <SignOutButton label="Switch account" size="xs" className="col-start-2 justify-self-end" />
    </div>
  )
}
