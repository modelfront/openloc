import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { requestSignupCode, verifySignupCode } from '@/api'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { TextLink } from '@/components/ui/text-link'
import { TwoStepCodeForm } from '@/components/auth/TwoStepCodeForm'
import { errorText } from '@/lib/error-text'
import { landPasswordSignIn } from '@/lib/sign-in-landing'
import { NEW_PASSWORD_HINT, signUpSchema, type NewAccountValues } from '@/lib/new-account-schema'

/**
 * Sign-up with a work email and a password: the server emails a 6-digit code,
 * and the code creates the account and signs the person in.
 */
export function PasswordSignUp({ next }: { next?: string }) {
  const navigate = useNavigate()
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  // The details the code was sent for, and the token of that request; the
  // code step shows while set.
  const [sent, setSent] = useState<{ values: NewAccountValues; token: string } | null>(null)
  const [verifying, setVerifying] = useState(false)
  const [resending, setResending] = useState(false)
  const { register, handleSubmit, formState: { errors, isSubmitting } } = useForm<NewAccountValues>({
    resolver: zodResolver(signUpSchema),
    defaultValues: { name: '', email: '', password: '', confirm: '' },
  })

  const send = async (v: NewAccountValues) => {
    const { signup_token } = await requestSignupCode(v.email.trim(), v.password, v.name.trim())
    setSent({ values: v, token: signup_token })
  }

  const onSubmit = async (v: NewAccountValues) => {
    setError('')
    setNotice('')
    try {
      await send(v)
    } catch (err) {
      setError(errorText(err, 'Could not send the code.'))
    }
  }

  const resend = async () => {
    if (!sent) return
    setError('')
    setNotice('')
    setResending(true)
    try {
      await send(sent.values)
      setNotice('We sent a new code.')
    } catch (err) {
      setError(errorText(err, 'Could not send the code.'))
    } finally {
      setResending(false)
    }
  }

  const verify = async (code: string) => {
    if (!sent) return
    setError('')
    setNotice('')
    setVerifying(true)
    try {
      landPasswordSignIn(await verifySignupCode(sent.values.email.trim(), code, sent.token), navigate, next)
    } catch (err) {
      setError(errorText(err, 'That code is not right. Try again.'))
    } finally {
      setVerifying(false)
    }
  }

  if (sent) {
    return (
      <div className="space-y-3">
        <p className="text-sm text-gray-600 dark:text-gray-300">
          We sent a code to <span className="font-medium">{sent.values.email.trim()}</span>. It expires in 15 minutes.
        </p>
        {error && <Alert tone="error">{error}</Alert>}
        {notice && <p className="text-sm text-gray-600 dark:text-gray-300" role="status">{notice}</p>}
        <TwoStepCodeForm label="Code from the email" backup={false} submitLabel="Create account" pending={verifying} onSubmit={code => { void verify(code) }} />
        <div className="flex justify-between gap-2 text-xs">
          <TextLink tone="muted" disabled={resending} onClick={() => { void resend() }}>
            Send a new code
          </TextLink>
          <TextLink tone="muted" onClick={() => { setSent(null); setError(''); setNotice('') }}>
            Use another email
          </TextLink>
        </div>
      </div>
    )
  }

  return (
    <form onSubmit={handleSubmit(onSubmit)} className="space-y-3" noValidate>
      {error && <Alert tone="error">{error}</Alert>}
      <FormField label="Your name" error={errors.name?.message} required>
        <Input autoComplete="name" aria-label="Your name" {...register('name')} />
      </FormField>
      <FormField label="Work email" error={errors.email?.message} required>
        <Input type="email" autoComplete="email" aria-label="Work email" placeholder="you@company.com" {...register('email')} />
      </FormField>
      <FormField label="Password" error={errors.password?.message} description={NEW_PASSWORD_HINT} required>
        <Input type="password" autoComplete="new-password" aria-label="Password" {...register('password')} />
      </FormField>
      <FormField label="Repeat password" error={errors.confirm?.message} required>
        <Input type="password" autoComplete="new-password" aria-label="Repeat password" {...register('confirm')} />
      </FormField>
      <Button type="submit" variant="contrast" className="w-full" loading={isSubmitting}>
        Send code
      </Button>
      <p className="text-center text-xs text-gray-500 dark:text-gray-400">
        Invited by your team? Use the link in your invitation email. <TextLink tone="muted" to="/forgot-password">Forgot password?</TextLink>
      </p>
    </form>
  )
}
