import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Button } from '@/components/ui/button'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'

const schema = z.object({
  code: z.string().trim().min(6, 'Enter the 6-digit code or a backup code.'),
})
type Values = z.infer<typeof schema>

/**
 * One field for a two-step code: the authenticator app's 6 digits, or a
 * backup code (xxxxx-xxxxx) when `backup` allows it. The sign-in code page,
 * the sign-in-required screen and the settings dialogs use it, and the
 * sign-up page for the code sent by email.
 */
export function TwoStepCodeForm({ id, label, submitLabel, pending, onSubmit, backup = true, hideSubmit = false, autoFocus = true }: {
  /** The form's id, for a submit button outside it (a dialog footer). */
  id?: string
  /** The field's label; by default it names the authenticator app. */
  label?: string
  submitLabel: string
  pending: boolean
  onSubmit: (code: string) => void
  /** Accept a backup code too. */
  backup?: boolean
  /** The submit button sits elsewhere (`form={id}`). */
  hideSubmit?: boolean
  autoFocus?: boolean
}) {
  const { register, handleSubmit, formState: { errors, isValid } } = useForm<Values>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { code: '' },
  })
  return (
    <form id={id} onSubmit={handleSubmit(v => onSubmit(v.code.trim()))} className="space-y-3">
      <FormField label={label ?? (backup ? 'Code from your app, or a backup code' : 'Code from your app')} error={errors.code?.message} required>
        <Input
          {...register('code')}
          autoComplete="one-time-code"
          inputMode={backup ? 'text' : 'numeric'}
          autoFocus={autoFocus}
          placeholder="123456"
          data-testid="two-step-code"
        />
      </FormField>
      {!hideSubmit && (
        <Button type="submit" className="w-full" loading={pending} disabled={!isValid} disabledReason="Enter the code first.">
          {submitLabel}
        </Button>
      )}
    </form>
  )
}
