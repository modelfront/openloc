import { useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { useForm, Controller } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Button, MISSING_REQUIRED_REASON } from '@/components/ui/button'
import { Combobox } from '@/components/ui/combobox'
import { Input } from '@/components/ui/input'
import { FormField } from '@/components/ui/form-field'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { apiErrorCode, createInvite } from '../../api'
import { ROLE_DESCRIPTIONS, roleLabel } from '../../lib/roles'
import { queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'

// The server's limit on a vendor org's name.
const ORG_NAME_MAX = 120

function inviteSchema(withOrgName: boolean) {
  return z.object({
    orgName: withOrgName
      ? z.string().trim().min(1, 'Name is required').max(ORG_NAME_MAX, `At most ${ORG_NAME_MAX} characters`)
      : z.string(),
    email: z.string().email('Valid email is required'),
    role: z.string().min(1),
  })
}
type InviteFormValues = z.infer<ReturnType<typeof inviteSchema>>

/**
 * A button in the Members list's header that opens an email invite form in a
 * popup. With one role there is no role picker: every invite gets that role.
 * `orgNameField` adds a required name field before the email: the invite then
 * creates an org of that name (a vendor org), with the invitee as its admin.
 * The popup closes once the invite is saved. No useScrollToError: it focuses
 * the first invalid field whenever the errors change, so leaving the empty
 * first field for the second one would pull the cursor back; the errors show
 * under each field of this short form instead. `email` fills the address in
 * and `trigger` replaces the header button, for a row that invites the person
 * it shows (a join request).
 */
export function InviteDialog({
  title, submitLabel = 'Send invite', description, icon, roles, placeholder, testIdPrefix, guide, emailLabel = 'Email', orgNameField, email = '', role = roles[0], trigger,
}: {
  title: string
  /** The submit button's words. */
  submitLabel?: string
  /** What the invite does, under the popup's title. */
  description: ReactNode
  icon: ReactNode
  roles: [string, ...string[]]
  placeholder: string
  testIdPrefix: string
  guide: string
  emailLabel?: string
  orgNameField?: { label: string; placeholder: string }
  /** The address the form starts with. */
  email?: string
  /** The role the form starts with; empty makes the inviter pick one. */
  role?: string
  /** What opens the popup, in place of the header button. */
  trigger?: (open: () => void) => ReactNode
}) {
  const {
    register,
    control,
    handleSubmit,
    reset,
    watch,
    formState: { errors, isValid },
  } = useForm<InviteFormValues>({
    resolver: zodResolver(inviteSchema(!!orgNameField)),
    // Validate on submit, not on blur: closing the popup takes the focus out of
    // a field, and a blur check would flash its error as the popup fades. Send
    // stays disabled, with the reason, until the form is valid.
    mode: 'onSubmit',
    defaultValues: { orgName: '', email, role },
  })
  const [open, setOpen] = useState(false)
  const queryClient = useQueryClient()
  const finish = () => {
    reset()
    setOpen(false)
  }

  const inviteMut = useMutationWithToast({
    mutationFn: (v: InviteFormValues) => createInvite(v.email, v.role, orgNameField ? v.orgName : undefined),
    // A customer of the organization is moved to the team, with no email.
    successMessage: (data, v) => 'moved' in data
      ? `${v.email} moved to the team as ${roleLabel(data.role)}`
      : `Invite sent to ${v.email}`,
    errorMessage: v => `Could not add ${v.email}`,
    invalidateKeys: [queryKeys.invites.all, queryKeys.members.all],
    onSuccess: finish,
    // The invite is saved but its email did not go out: the server's message
    // says so, and the invite shows in the list, ready to resend.
    errorToast: err => apiErrorCode(err) !== 'invite_email_failed',
    onError: err => {
      if (apiErrorCode(err) !== 'invite_email_failed') return
      toast.error(err.message)
      void queryClient.invalidateQueries({ queryKey: queryKeys.invites.all })
      finish()
    },
  })
  // Opening starts from `email` as it is now: a table re-uses a row's popup
  // for whichever person moves into that row.
  const openDialog = () => {
    reset({ orgName: '', email, role })
    setOpen(true)
  }
  const close = (next: boolean) => {
    setOpen(next)
    if (!next) reset()
  }

  return (
    <>
      {trigger ? trigger(openDialog) : (
        <Button variant="outline" size="sm" onClick={openDialog} data-testid={`${testIdPrefix}-open`} data-guide={guide} startIcon={icon}>
          {title}
        </Button>
      )}
      <Dialog open={open} onOpenChange={close} keepOpen={inviteMut.isPending}>
        <DialogContent className="sm:max-w-md" data-testid={`${testIdPrefix}-dialog`}>
          <form onSubmit={handleSubmit(v => inviteMut.mutate({ ...v, email: v.email.trim() }))}>
            <DialogHeader>
              <DialogTitle>{title}</DialogTitle>
              <DialogDescription>{description}</DialogDescription>
            </DialogHeader>
            <div className="space-y-4 py-4">
              {orgNameField && (
                <FormField label={orgNameField.label} error={errors.orgName?.message} required>
                  <Input
                    {...register('orgName')}
                    placeholder={orgNameField.placeholder}
                    maxLength={ORG_NAME_MAX}
                    data-testid={`${testIdPrefix}-org-name`}
                  />
                </FormField>
              )}
              <FormField label={emailLabel} error={errors.email?.message} required>
                <Input {...register('email')} type="email" placeholder={placeholder} data-testid={`${testIdPrefix}-email`} />
              </FormField>
              {roles.length > 1 && (
                <FormField label="Role" error={errors.role?.message}>
                  <Controller
                    control={control}
                    name="role"
                    render={({ field }) => (
                      <Combobox
                        value={field.value}
                        onChange={field.onChange}
                        options={roles.map(value => ({ value, label: roleLabel(value) }))}
                        searchable={false}
                        placeholder="Pick a role"
                        className="w-full"
                        data-testid={`${testIdPrefix}-role`}
                      />
                    )}
                  />
                  {ROLE_DESCRIPTIONS[watch('role')] && (
                    <p className="mt-1 text-xs text-gray-500 dark:text-gray-400" data-testid={`${testIdPrefix}-role-hint`}>
                      {ROLE_DESCRIPTIONS[watch('role')]}
                    </p>
                  )}
                </FormField>
              )}
            </div>
            <DialogFooter>
              <Button type="button" variant="ghost" onClick={() => close(false)} disabled={inviteMut.isPending}>
                Cancel
              </Button>
              <Button
                type="submit"
                disabled={inviteMut.isPending || !isValid}
                disabledReason={isValid ? undefined : orgNameField ? MISSING_REQUIRED_REASON : watch('role') ? 'Enter a valid email address first.' : 'Pick a role first.'}
                loading={inviteMut.isPending}
                data-testid={`${testIdPrefix}-submit`}
              >
                {submitLabel}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </>
  )
}
