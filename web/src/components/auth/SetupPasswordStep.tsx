import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { setUpFirstOrg, type AuthRequestError } from '@/api'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { landPasswordSignIn } from '@/lib/sign-in-landing'
import { errorText } from '@/lib/error-text'

const schema = z
  .object({
    name: z.string().trim().min(1, 'Enter your name.'),
    email: z.string().trim().email('Enter a valid email address.'),
    password: z.string().min(8, 'Use at least 8 characters.').max(72, 'Use at most 72 characters.'),
    confirm: z.string(),
  })
  .refine((v) => v.password === v.confirm, { message: 'The passwords do not match.', path: ['confirm'] })

type Values = z.infer<typeof schema>

/** The setup wizard's last step with Password: the owner's account. */
export function SetupPasswordStep({ orgName, onBack, onSetupDone }: { orgName: string; onBack: () => void; onSetupDone: () => void }) {
  const navigate = useNavigate()
  const [serverError, setServerError] = useState('')
  const { register, handleSubmit, formState: { errors, isSubmitting } } = useForm<Values>({
    resolver: zodResolver(schema),
    defaultValues: { name: '', email: '', password: '', confirm: '' },
  })

  const onSubmit = async (v: Values) => {
    setServerError('')
    try {
      landPasswordSignIn(await setUpFirstOrg({ org_name: orgName, name: v.name.trim(), email: v.email.trim(), password: v.password }), navigate)
    } catch (err) {
      if ((err as AuthRequestError).code === 'setup_done') return onSetupDone()
      setServerError(errorText(err, 'Could not set up the server.'))
    }
  }

  return (
    <form onSubmit={handleSubmit(onSubmit)} className="space-y-3" noValidate>
      {serverError && <Alert tone="error">{serverError}</Alert>}
      <FormField label="Your name" error={errors.name?.message} required>
        <Input autoFocus autoComplete="name" aria-label="Your name" {...register('name')} />
      </FormField>
      <FormField label="Email" error={errors.email?.message} required>
        <Input type="email" autoComplete="email" aria-label="Email" placeholder="you@company.com" {...register('email')} />
      </FormField>
      <FormField label="Password" error={errors.password?.message} required>
        <Input type="password" autoComplete="new-password" aria-label="Password" placeholder="At least 8 characters" {...register('password')} />
      </FormField>
      <FormField label="Repeat password" error={errors.confirm?.message} required>
        <Input type="password" autoComplete="new-password" aria-label="Repeat password" {...register('confirm')} />
      </FormField>
      <div className="flex gap-2">
        <Button type="button" variant="outline" onClick={onBack}>Back</Button>
        <Button type="submit" className="flex-1" disabled={isSubmitting}>
          {isSubmitting ? 'Setting up...' : 'Create organization & sign in'}
        </Button>
      </div>
    </form>
  )
}
