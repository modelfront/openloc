import { useState } from 'react'
import { useParams } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { Alert } from '@/components/ui/alert'
import { AuthCard, AuthScreen } from '@/components/auth/AuthCard'
import { confirmEmailChange, adoptCookieSession, EMAIL_CHANGE_ERRORS, type AuthRequestError } from '../api'
import { usePageTitle } from '../hooks/usePageTitle'

// Redeems an email-change link. It asks for a click first, so a mail scanner
// that opens the link changes nothing. On success the server has signed this
// browser in afresh (cookie only) and every org is waiting to enable the
// person: the org picker says so.
export default function ConfirmEmail() {
  usePageTitle('Confirm your new sign-in email')
  const { token } = useParams<{ token: string }>()
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')

  const confirm = async () => {
    setError('')
    setSubmitting(true)
    try {
      await confirmEmailChange(token!)
      adoptCookieSession()
      // A full load, so nothing cached from the old session survives.
      window.location.href = '/select-org?email_changed=1'
    } catch (err) {
      const e = err as AuthRequestError
      setError(e.message || EMAIL_CHANGE_ERRORS.failed)
      setSubmitting(false)
    }
  }

  return (
    <AuthScreen>
      <AuthCard
        title="Confirm your new sign-in email"
        subtitle="Your access to every organization will be disabled until an owner or admin there enables it."
      >
        {error && <Alert tone="error" className="mb-3" data-testid="confirm-email-error">{error}</Alert>}
        <Button type="button" className="w-full" loading={submitting} onClick={() => { void confirm() }} data-testid="confirm-email-submit">
          Confirm new email
        </Button>
      </AuthCard>
    </AuthScreen>
  )
}
