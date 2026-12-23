import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AuthCard } from '@/components/auth/AuthCard'
import { Button } from '@/components/ui/button'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { PapersConsent } from '@/components/store-terms/PapersConsent'
import { createOrg, getAuthConfig, ApiError, START_TRIAL_PATH } from '../api'
import { emailDomain } from '@/lib/email-domain'
import { queryKeys } from '@/lib/query-keys'
import { capitalize } from '@/lib/utils'

// Personal/free email providers can't create an org (mirrors the backend
// blocklist in internal/auth/freemail.go). Client-side check is UX-only — the
// backend is authoritative — so we keep just the common ones to steer the copy.
const FREE_PROVIDERS = new Set([
  'gmail.com', 'googlemail.com', 'outlook.com', 'hotmail.com', 'live.com',
  'yahoo.com', 'icloud.com', 'me.com', 'aol.com', 'proton.me', 'protonmail.com',
  'gmx.com', 'mail.com', 'yandex.com', 'qq.com',
])

function orgNameFromDomain(domain: string): string {
  const label = (domain.split('.')[0] || '').trim()
  if (!label) return ''
  return capitalize(label)
}

// The create organization page's card: an identity with no org creates
// one derived from their work-email domain and becomes its owner (pending
// operator approval). Free-email accounts can't — they must be invited. The
// creator ticks the Store Terms for the whole organization; on a server we
// host and share, the papers instead, and goes on to the page that starts
// its trial.
export function CreateOrgCard({ email }: { email?: string }) {
  const domain = emailDomain(email)
  const defaultName = orgNameFromDomain(domain)
  const qc = useQueryClient()
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [termsAccepted, setTermsAccepted] = useState(false)
  const isFree = domain !== '' && FREE_PROVIDERS.has(domain)
  const config = useQuery({ queryKey: queryKeys.auth.config, queryFn: getAuthConfig })
  const papers = config.data?.papers ?? []
  const askPapers = papers.length > 0
  // A server we host and share lists its papers; any other the Store Terms.
  const tick = askPapers ? papers : config.data?.store_terms ? [config.data.store_terms] : []

  const create = useMutation({
    mutationFn: () => createOrg(name.trim() || undefined, askPapers ? { papers: termsAccepted ? papers : [] } : { acceptStoreTerms: termsAccepted }),
    onSuccess: (created) => {
      // Full reload — the returned token is for the new (pending) org.
      window.location.href = created.trial_waiting ? START_TRIAL_PATH : '/awaiting-approval'
    },
    onError: (err: unknown) => {
      const code = err instanceof ApiError ? (err.body as { error?: { code?: unknown } } | undefined)?.error?.code : undefined
      const msg = err instanceof ApiError ? err.message : 'Could not create organization'
      // A changed list, or none yet: show the current one, to be ticked again.
      if (code === 'papers_changed' || code === 'papers_not_loaded') { setTermsAccepted(false); void config.refetch() }
      setError(code === 'free_email'
        ? 'Personal email addresses can’t create an organization. Use your work email, or ask an admin to invite you.'
        : msg)
      // Someone created the domain's org, here or in another region, while this
      // form was open: the page asks again and shows where to go instead.
      if (code === 'other_region') void qc.invalidateQueries({ queryKey: queryKeys.auth.otherRegion })
      if (code === 'domain_taken') void qc.invalidateQueries({ queryKey: queryKeys.auth.me })
    },
  })

  if (isFree) {
    return (
      <AuthCard title="Create your organization">
        <p className="text-sm text-gray-500 dark:text-gray-400">
          Personal email accounts can&rsquo;t create an organization. Ask your administrator for an invite.
        </p>
      </AuthCard>
    )
  }

  return (
    <AuthCard
      title="Create your organization"
      subtitle={domain && <>For <span className="font-medium">{domain}</span>. You will be its owner.</>}
    >
      <FormField label="Organization name" className="mb-3">
        <Input
          type="text"
          value={name}
          onChange={e => { setName(e.target.value); setError('') }}
          placeholder={defaultName || 'Organization name'}
        />
      </FormField>

      {tick.length > 0 && <PapersConsent papers={tick} checked={termsAccepted} onChange={setTermsAccepted} className="mb-3" />}

      {error && (
        <p className="text-sm text-red-600 dark:text-red-400 mb-3">{error}</p>
      )}

      <Button
        onClick={() => { setError(''); create.mutate() }}
        disabled={create.isPending || !termsAccepted}
        disabledReason={!termsAccepted ? 'Tick the box first.' : undefined}
        className="w-full"
      >
        {create.isPending ? 'Creating…' : 'Create organization'}
      </Button>
      {!askPapers && (
        <p className="text-xs text-gray-400 dark:text-gray-500 mt-2 text-center">
          New organizations are reviewed by our team before activation.
        </p>
      )}
    </AuthCard>
  )
}
