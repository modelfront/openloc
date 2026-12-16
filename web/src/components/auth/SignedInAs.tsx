import { useState } from 'react'
import { Mail } from 'lucide-react'
import type { UserProfile } from '@/api'
import { Button } from '@/components/ui/button'
import { SignOutButton } from './AuthCard'
import { ChangeEmailDialog } from './ChangeEmailDialog'

/**
 * Who is signed in (the email alone), with Switch account (it signs this one out)
 * and, with `changeEmail`, to another sign-in email. Just "Sign out" for a
 * demo visit, an operator signed in as someone, or an unknown account. Its
 * lines are items of the header's grid (`contents`): the email shares the
 * wordmark's row, the buttons go under it in the second column.
 */
export function SignedInAs({ me, changeEmail = false }: { me: UserProfile | undefined; changeEmail?: boolean }) {
  const [changing, setChanging] = useState(false)
  if (!me || me.demo || me.impersonating) return <SignOutButton />
  return (
    <div className="contents text-xs text-gray-500 dark:text-gray-400">
      {/* px-2 is the xs button's own padding, so the email and the button text end together. */}
      <p className="col-start-2 justify-self-end wrap-anywhere px-2 text-right text-xs font-medium text-gray-900 dark:text-gray-100" data-testid="org-picker-email">{me.email}</p>
      {changeEmail && (
        <Button type="button" variant="outline" size="xs" className="col-start-2 mt-1 justify-self-end" startIcon={<Mail />} onClick={() => setChanging(true)} data-testid="org-picker-change-email">
          Change sign-in email
        </Button>
      )}
      <SignOutButton label="Switch account" size="xs" className="col-start-2 justify-self-end" />
      {changing && <ChangeEmailDialog from="orgs" onClose={() => setChanging(false)} />}
    </div>
  )
}
