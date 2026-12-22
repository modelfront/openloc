import { useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { Copy } from 'lucide-react'
import { setUpWithProvider, type AuthRequestError, type SetupProvider, type SetupProviders } from '@/api'
import { Alert } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { CopyLinkButton } from '@/components/ui/copy-link-button'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { errorText } from '@/lib/error-text'

export const PROVIDER_NAME: Record<SetupProvider, string> = { google: 'Google', microsoft: 'Microsoft' }

/** The steps in the provider's console, around the redirect address to copy. */
const CONSOLE: Record<SetupProvider, { before: string[]; after: string[] }> = {
  google: {
    before: ['In Google Cloud, create an OAuth client for a web application.', 'Add this address as an authorized redirect URI:'],
    after: ['Copy the client ID and secret here.'],
  },
  microsoft: {
    before: ['In Microsoft Entra, register an app.', 'Add this address as a Web redirect URI:'],
    after: ['Under Token configuration, add the optional claims email and xms_edov.', 'Create a client secret, then copy the client ID and secret here.'],
  },
}

/** A redirect address on this computer works with a real provider, but only from this computer. */
function isLocalAddress(url: string): boolean {
  try {
    const host = new URL(url).hostname
    return host === 'localhost' || host === '127.0.0.1' || host === '[::1]' || host.endsWith('.localhost')
  } catch {
    return false
  }
}

/** A read-only address with a copy button. */
function AddressRow({ url, label }: { url: string; label: string }) {
  return (
    <div className="flex gap-2">
      <Input readOnly value={url} aria-label={label} className="flex-1 font-mono text-xs" />
      <CopyLinkButton iconOnly icon={Copy} url={url} label={`Copy ${label.toLowerCase()}`} toastMessage="Address copied" />
    </div>
  )
}

/** What the server says when a provider sign-in during setup failed (`/setup?error=`). */
export function setupErrorText(code: string, provider: SetupProvider): string {
  if (code === 'oauth_failed') return `${PROVIDER_NAME[provider]} sign-in did not work. Check the client ID, the secret and the redirect address.`
  if (code === 'invalid_state') return 'The sign-in timed out. Please try again.'
  return 'Something went wrong. Please try again.'
}

/**
 * The secret may stay empty for the saved client ID: the server keeps the
 * saved secret. A new client ID needs its own secret.
 */
const schemaFor = (savedClientId: string) => z.object({
  clientId: z.string().trim().min(1, 'Enter the client ID.'),
  clientSecret: z.string(),
}).refine(
  (v) => v.clientSecret.trim() !== '' || (savedClientId !== '' && v.clientId.trim() === savedClientId),
  { path: ['clientSecret'], message: 'Enter the client secret.' },
)

type Values = z.infer<ReturnType<typeof schemaFor>>

/**
 * The setup wizard's last step with Google or Microsoft: the keys to save
 * (filled in when the server has them), then the provider's sign-in.
 * The person the provider verifies becomes the owner.
 */
export function SetupProviderStep({ orgName, acceptStoreTerms, provider, providers, initialError, onBack, onSetupDone }: {
  orgName: string
  /** The tick on the Store Terms, from the first step. */
  acceptStoreTerms: boolean
  provider: SetupProvider
  providers: SetupProviders
  initialError: string
  onBack: () => void
  onSetupDone: () => void
}) {
  const [serverError, setServerError] = useState(initialError)
  const saved = providers[provider]
  // Keys from the environment, or saved ones the server cannot write over.
  const locked = saved.preset || (providers.save_problem !== '' && saved.secret_saved)
  const name = PROVIDER_NAME[provider]
  const savedClientId = saved.secret_saved ? saved.client_id : ''
  const { register, handleSubmit, watch, formState: { errors, isSubmitting } } = useForm<Values>({
    resolver: zodResolver(schemaFor(savedClientId)),
    defaultValues: { clientId: saved.client_id, clientSecret: '' },
  })
  const keepsSecret = savedClientId !== '' && watch('clientId').trim() === savedClientId

  const onSubmit = async (v: Values) => {
    setServerError('')
    try {
      const { redirect } = await setUpWithProvider({ org_name: orgName, provider, client_id: v.clientId.trim(), client_secret: v.clientSecret.trim(), accept_store_terms: acceptStoreTerms })
      window.location.assign(redirect)
    } catch (err) {
      if ((err as AuthRequestError).code === 'setup_done') return onSetupDone()
      setServerError(errorText(err, 'Could not save the keys.'))
    }
  }

  return (
    <form onSubmit={handleSubmit(onSubmit)} className="space-y-3" noValidate>
      {serverError && <Alert tone="error">{serverError}</Alert>}
      <ol className="list-decimal space-y-2 pl-5 text-sm">
        {CONSOLE[provider].before.map((line) => <li key={line}>{line}</li>)}
      </ol>
      {isLocalAddress(providers[provider].redirect_url) ? (
        <>
          <p className="text-xs text-muted-foreground">URI for testing on this computer:</p>
          <AddressRow url={providers[provider].redirect_url} label="Redirect address" />
          <p className="text-xs text-muted-foreground">URI for a hosted server:</p>
          <AddressRow url={`https://yourhosting.com/api/auth/${provider}/callback`} label="Hosted redirect address" />
        </>
      ) : (
        <AddressRow url={providers[provider].redirect_url} label="Redirect address" />
      )}
      <ol start={CONSOLE[provider].before.length + 1} className="list-decimal space-y-2 pl-5 text-sm">
        {CONSOLE[provider].after.map((line) => <li key={line}>{line}</li>)}
      </ol>
      <FormField label="Client ID" error={errors.clientId?.message} required>
        <Input autoFocus={!locked} readOnly={locked} autoComplete="off" aria-label="Client ID" {...register('clientId')} />
      </FormField>
      <FormField label="Client secret" error={errors.clientSecret?.message} required={!keepsSecret}>
        <Input type="password" readOnly={locked} autoComplete="off" aria-label="Client secret"
          placeholder={locked ? 'Saved' : keepsSecret ? 'Saved. Leave empty to keep it.' : undefined}
          {...register('clientSecret')} />
      </FormField>
      {locked && <p className="text-xs text-muted-foreground">These keys are set on the server and cannot be changed here.</p>}
      <div className="flex gap-2">
        <Button type="button" variant="outline" onClick={onBack}>Back</Button>
        <Button type="submit" className="flex-1" disabled={isSubmitting}>
          {isSubmitting ? 'Saving...' : `Continue with ${name}`}
        </Button>
      </div>
    </form>
  )
}
