import { useState } from 'react'
import { PowerOff } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { FormField } from '@/components/ui/form-field'
import { Alert } from '@/components/ui/alert'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { GoogleSignInButton, MicrosoftSignInButton } from './SsoButtons'
import { OrDivider } from './OrDivider'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { errorText } from '@/lib/error-text'
import {
  ApiError, emailChangeSsoHref, getAuthConfig, getEmailChange, requestEmailChange,
  type EmailChangeCheck, type EmailChangeFrom,
} from '@/api'

const schema = z.object({
  email: z.string().trim().min(1, 'Enter the new email address.').email('Enter a valid email address.'),
})
type Values = z.infer<typeof schema>

/**
 * Changes the email the person signs in with, for every organization they
 * are in. First it says what will happen; when some org would be left with
 * nobody who could enable them again, it says what to do there instead. The
 * new address is proven by a link mailed to it, or by signing in to Google
 * or Microsoft with it. Any signed-in person; the server refuses an operator
 * logged in as an org and a platform operator's address.
 */
export function ChangeEmailDialog({ from, onClose }: { from: EmailChangeFrom; onClose: () => void }) {
  const check = useQuery({ queryKey: queryKeys.auth.emailChange, queryFn: getEmailChange, staleTime: 0 })
  const { data: config } = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })
  const [sentTo, setSentTo] = useState<string | null>(null)
  const sso = !!(config?.google_enabled || config?.microsoft_enabled)

  const { register, handleSubmit, formState: { errors, isValid } } = useForm<Values>({
    resolver: zodResolver(schema),
    mode: 'onTouched',
    defaultValues: { email: '' },
  })
  const send = useMutationWithToast({
    mutationFn: (email: string) => requestEmailChange(email),
    successMessage: r => `Link sent to ${r.sent_to}`,
    errorMessage: 'Failed to send the link',
    onSuccess: r => setSentTo(r.sent_to),
  })

  return (
    <Dialog open onOpenChange={open => { if (!open) onClose() }} keepOpen={send.isPending}>
      <DialogContent className="sm:max-w-md" data-testid="change-email-dialog">
        <DialogHeader>
          <DialogTitle>Change sign-in email</DialogTitle>
          {check.data && <DialogDescription className="break-all">You sign in as {check.data.email}.</DialogDescription>}
        </DialogHeader>

        {check.isLoading ? (
          <LoadingPlaceholder size="sm" />
        ) : check.isError ? (
          check.error instanceof ApiError && check.error.status === 403
            ? <Alert tone="error">{errorText(check.error, "Your email can't be changed here.")}</Alert>
            : <LoadFailed what="your organizations" error={check.error} onRetry={() => { void check.refetch() }} />
        ) : check.data && check.data.blocked.length > 0 ? (
          <BlockedNotice check={check.data} />
        ) : sentTo ? (
          <Alert tone="warning" title="Check your inbox" data-testid="change-email-sent">
            We sent a link to <strong className="break-all">{sentTo}</strong>. Open it within 1 hour to finish the change.
          </Alert>
        ) : check.data && (
          <div className="space-y-4">
            <WhatHappens check={check.data} />
            {/* The sign-in page's choices, in its order: providers, then email.
                The line keeps people from picking the account they sign in with now. */}
            {sso && <p className="text-sm text-gray-600 dark:text-gray-300" data-testid="change-email-sso-hint">Sign in with the new address:</p>}
            {config?.google_enabled && <GoogleSignInButton href={emailChangeSsoHref('google', from)} label="Continue with Google" />}
            {config?.microsoft_enabled && <MicrosoftSignInButton href={emailChangeSsoHref('microsoft', from)} label="Continue with Microsoft" />}
            {sso && check.data.link_available && <OrDivider />}
            {check.data.link_available && (
              <form id="change-email-form" onSubmit={handleSubmit(v => send.mutate(v.email))}>
                <FormField label="New email" error={errors.email?.message} required>
                  <Input type="email" autoComplete="email" placeholder="name@example.com" {...register('email')} data-testid="change-email-input" />
                </FormField>
              </form>
            )}
            {!check.data.link_available && config && !sso && (
              <Alert tone="error" data-testid="change-email-unavailable">
                This server sends no email and has no Google or Microsoft sign-in, so it can't confirm a new address.
              </Alert>
            )}
          </div>
        )}

        <DialogFooter>
          {/* Before the change starts, the X closes the dialog: no Cancel. */}
          {(sentTo || (check.data?.blocked.length ?? 0) > 0) && (
            <Button type="button" variant="outline" onClick={onClose}>Close</Button>
          )}
          {check.data && check.data.link_available && check.data.blocked.length === 0 && !sentTo && (
            <Button
              type="submit"
              form="change-email-form"
              loading={send.isPending}
              disabled={!isValid}
              disabledReason="Enter a valid email address first."
              data-testid="change-email-send"
            >
              Send confirmation link
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

/** The organizations the change turns access off in, and what comes after. */
function WhatHappens({ check }: { check: EmailChangeCheck }) {
  if (check.orgs.length === 0) {
    return <p className="text-sm text-gray-600 dark:text-gray-300">You will sign in with the new address from then on.</p>
  }
  return (
    <Alert tone="warning" title={check.orgs.length === 1 ? 'This changes your email in your organization' : `This changes your email in all ${check.orgs.length} organizations you are in`} data-testid="change-email-orgs">
      <ul className="mt-1 list-disc pl-5">
        {check.orgs.map(o => <li key={o.tenant_id}>{o.name}</li>)}
      </ul>
      <p className="mt-2">
        Your access to each one stays off until an owner or admin there enables it again. Your tasks stay yours.
      </p>
    </Alert>
  )
}

/** Why the change can't happen yet, and what to do, org by org. */
function BlockedNotice({ check }: { check: EmailChangeCheck }) {
  const needsOwner = check.blocked.some(o => o.needs === 'owner')
  const needsAdmin = check.blocked.some(o => o.needs !== 'owner')
  const role = needsOwner && needsAdmin ? 'an owner or admin' : needsOwner ? 'an owner' : 'an admin'
  return (
    <Alert tone="warning" icon={<PowerOff />} title="Your access will be disabled after the change" data-testid="change-email-blocked">
      <p data-testid="change-email-blocked-why">Make another member {role}, so they can enable you again.</p>
      {check.blocked.map(o => (
        <div key={o.tenant_id} className="mt-3" data-testid={`change-email-blocked-${o.tenant_id}`}>
          <p className="font-medium">{o.name}</p>
          <ol className="mt-1 list-decimal space-y-1 pl-5">
            <li>Go to your name (top right) → <strong>Organization settings</strong> → <strong>People</strong></li>
            <li>Click a member → <strong>Role: {o.needs === 'owner' ? 'Owner' : 'Admin'}</strong> → <strong>Save</strong></li>
          </ol>
        </div>
      ))}
    </Alert>
  )
}
