import { useEffect, useMemo, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { ImageUp } from 'lucide-react'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { DialogFooter } from '@/components/ui/dialog'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { submitOnEnter } from '@/lib/submit-on-enter'

// The server's limits (extension.checkDetails), in characters as it counts
// them: code points, so an emoji is one.
const MAX_NAME = 80
const MAX_DESCRIPTION = 500
const chars = (s: string) => [...s].length
const limited = (max: number) => z.string().trim().refine(s => chars(s) <= max, `At most ${max} characters.`)

export interface IntegrationDetailsValues {
  name: string
  description: string
  /** A new logo; null keeps the one shown. */
  icon: File | null
}

/**
 * The name, description and logo people see for an integration uploaded by
 * hand, with its Cancel and submit buttons: the second step of an upload
 * (filled from the zip) and the edit of an added one (filled with its
 * values). A server error on `name`, `description` or `icon` shows under
 * that field; any other under the form.
 */
export function IntegrationDetailsForm({ initial, iconSrc, nameRequired, readOnly = false, requireChange = false, submitLabel, pending, error, onSubmit, onCancel, cancelLabel = 'Cancel', testId }: {
  initial: { name: string; description: string }
  /** The logo it has now; absent when it has none. */
  iconSrc?: string
  /** The name cannot be left empty: the zip names nothing, or it is an edit. */
  nameRequired: boolean
  /** The Store's listing names it: the fields show, and nothing can change. */
  readOnly?: boolean
  /** An edit of saved values: submit waits until something changed. */
  requireChange?: boolean
  submitLabel: string
  pending: boolean
  error: { field?: string; message: string } | null
  onSubmit: (values: IntegrationDetailsValues) => void
  onCancel: () => void
  cancelLabel?: string
  testId: string
}) {
  const schema = z.object({
    name: nameRequired && !readOnly ? limited(MAX_NAME).refine(s => s !== '', 'Enter a name.') : limited(MAX_NAME),
    description: limited(MAX_DESCRIPTION),
  })
  const { register, handleSubmit, formState: { errors, isDirty } } = useForm<{ name: string; description: string }>({
    resolver: zodResolver(schema),
    defaultValues: initial,
  })
  const [icon, setIcon] = useState<File | null>(null)
  const preview = useObjectURL(icon) ?? iconSrc
  // A logo address that serves none (an integration without one) shows no picture.
  const [broken, setBroken] = useState<string>()
  const fileInput = useRef<HTMLInputElement>(null)
  const submit = handleSubmit(v => onSubmit({ name: v.name.trim(), description: v.description.trim(), icon }))
  const fieldError = (field: string) => (error?.field === field ? error.message : undefined)
  const formError = error && !['name', 'description', 'icon'].includes(error.field ?? '') ? error.message : undefined

  return (
    <>
      <div className="space-y-4" data-testid={testId}>
        <FormField label="Name" required={nameRequired} error={errors.name?.message ?? fieldError('name')}>
          <Input {...register('name')} autoFocus={!readOnly} readOnly={readOnly} onKeyDown={submitOnEnter(submit)} data-testid={`${testId}-name`} />
        </FormField>
        <FormField label="Description" error={errors.description?.message ?? fieldError('description')}
          description={readOnly ? undefined : "A sentence on what it does. It shows on the integration's page."}>
          <Textarea {...register('description')} rows={3} readOnly={readOnly} data-testid={`${testId}-description`} />
        </FormField>
        <FormField label="Logo" error={fieldError('icon')} description={readOnly ? undefined : 'A square PNG of at most 64 KB.'}>
          <div className="flex items-center gap-3">
            {preview && preview !== broken && (
              <img src={preview} alt="" onError={() => setBroken(preview)}
                className="size-10 rounded border border-gray-200 dark:border-gray-700" data-testid={`${testId}-logo-preview`} />
            )}
            <input
              ref={fileInput}
              type="file"
              accept="image/png"
              className="hidden"
              data-testid={`${testId}-logo`}
              onChange={e => {
                const file = e.target.files?.[0]
                e.target.value = ''
                if (file) setIcon(file)
              }}
            />
            {!readOnly && (
              <Button variant="outline" size="sm" startIcon={<ImageUp />} onClick={() => fileInput.current?.click()}>
                {preview && preview !== broken ? 'Change logo' : 'Choose logo'}
              </Button>
            )}
          </div>
        </FormField>
        {readOnly && (
          <p className="text-sm text-gray-500 dark:text-gray-400" data-testid={`${testId}-listed`}>
            The Store&apos;s listing names this integration, so its name, description and logo come from the Store.
          </p>
        )}
        {formError && <p role="alert" className="text-xs text-red-500 dark:text-red-400" data-testid={`${testId}-error`}>{formError}</p>}
      </div>
      <DialogFooter>
        <Button variant="outline" onClick={onCancel} disabled={pending}>{cancelLabel}</Button>
        <Button loading={pending} onClick={submit} disabled={requireChange && !isDirty && !icon}
          disabledReason={NOTHING_CHANGED_REASON} data-testid={`${testId}-submit`}>{submitLabel}</Button>
      </DialogFooter>
    </>
  )
}

/** An object URL for file while it is set, revoked when it changes. */
function useObjectURL(file: File | null): string | undefined {
  const url = useMemo(() => (file ? URL.createObjectURL(file) : undefined), [file])
  useEffect(() => () => { if (url) URL.revokeObjectURL(url) }, [url])
  return url
}
