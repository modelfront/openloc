import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Copy } from 'lucide-react'
import {
  listAPITokens,
  createAPIToken,
  revokeAPIToken,
  type APIToken,
  type CreatedAPIToken,
  type TokenCapability,
} from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { Button } from '@/components/ui/button'
import type { Table } from '@tanstack/react-table'
import { DataTable, tableMeta, type ColumnDef } from '@/components/ui/data-table'
import { RowActionSlot, RowDeleteAction } from '@/components/list/RowAction'
import { listTableClass } from '@/components/list/list-row'
import ConfirmDialog from '@/components/ConfirmDialog'
import { SlimCollapsibleSection } from '@/components/layout/SlimCollapsibleSection'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { SectionInfo } from '@/components/ui/section-info'
import { Input } from '@/components/ui/input'
import { FormField } from '@/components/ui/form-field'
import { Combobox } from '@/components/ui/combobox'
import { Chip } from '@/components/ui/chip'
import { Alert } from '@/components/ui/alert'
import { CopyLinkButton } from '@/components/ui/copy-link-button'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'
import { TextLink } from '@/components/ui/text-link'
import { formatDate } from '@/lib/datetime-format'
import { isPortalHost } from '@/lib/portal-host'
import { AccessChip, ListDate } from './list-cells'

// Personal access keys — the credential Claude Code / Claude Desktop
// and headless agents use. Lives on the API page
// next to the provider API keys, since both answer "what can talk to this org's
// AI surface". Unlike those keys it is PER-USER and open to every role, which
// is why the page itself is not admin-gated.
//
// The whole UX turns on one constraint: the plaintext key exists only in the
// create response. If the user navigates away without copying it, it is gone and
// they must create another. So the reveal is a distinct, deliberately
// hard-to-miss state rather than a line in the table.

// Both pickers are the shared `Combobox`. No E2E drives them; the coverage is
// vitest, which handles the popover fine.
// If an E2E ever needs to set expiry/capability, prefer creating the key via
// the API over reverting these to selects.
const CAPABILITY_OPTIONS = [
  { value: 'read', label: 'Read only' },
  { value: 'write', label: 'Read and write' },
]

const EXPIRY_OPTIONS = [
  { days: 30, label: '30 days' },
  { days: 90, label: '90 days' },
  { days: 180, label: '180 days' },
  { days: 365, label: '1 year' },
]

/**
 * `portal` fits the section to someone who uses the translation portal only:
 * open, read-and-write by default (a portal request writes), a script as the
 * example name, and a link to the portal's API guide instead of MCP.
 * `defaultOpen` and `title` fit it to the API page.
 */
export function APITokensSection({ portal = false, defaultOpen = false, title = 'Access keys' }: {
  portal?: boolean
  defaultOpen?: boolean
  /** The section's title; the API page names it for what it lists. */
  title?: string
} = {}) {
  const { data: config } = useAppConfig()
  const [name, setName] = useState('')
  const [expiryDays, setExpiryDays] = useState(90)
  const [capability, setCapability] = useState<TokenCapability>(portal ? 'write' : 'read')
  const [revealed, setRevealed] = useState<CreatedAPIToken | null>(null)
  const [revokeTarget, setRevokeTarget] = useState<APIToken | null>(null)

  const { data: tokens, isLoading, isError, error, refetch } = useQuery({
    queryKey: queryKeys.apiTokens.mine,
    queryFn: () => listAPITokens(),
  })

  // Both listing scopes are invalidated: a manager viewing the org-wide list
  // would otherwise still see a key they just revoked.
  const invalidateKeys = [queryKeys.apiTokens.mine, queryKeys.apiTokens.all]

  const createMut = useMutationWithToast({
    mutationFn: () =>
      createAPIToken({ name: name.trim(), expires_in_days: expiryDays, capability }),
    successMessage: 'Access key created',
    errorMessage: 'Could not create access key',
    invalidateKeys,
    onSuccess: (data) => {
      setRevealed(data)
      setName('')
    },
  })

  const revokeMut = useMutationWithToast({
    mutationFn: (id: number) => revokeAPIToken(id),
    successMessage: 'Access key revoked',
    errorMessage: 'Could not revoke access key',
    invalidateKeys,
  })

  const tokenMeta: TokenTableMeta = { busy: revokeMut.isPending, onRevoke: setRevokeTarget }

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    if (!name.trim()) return
    createMut.mutate()
  }

  return (
    <SlimCollapsibleSection
      title={title}
      defaultOpen={defaultOpen || portal}
      data-testid="api-tokens-section"
      description={portal ? <>
        An access key lets your own scripts{isPortalHost() && ' and AI tools'} send translations to the portal.{' '}
        <TextLink href={siteLink(config, '/api-docs/guides/translation-portal')} newTab data-testid="api-tokens-portal-guide">
          How to use the portal API
        </TextLink>
      </> : undefined}
      info={portal ? undefined : (
        <SectionInfo label="About access">
          For tools that cannot sign in, and for your own scripts: an access key connects them to OpenLoc via MCP or the API.
        </SectionInfo>
      )}
    >
      {revealed && <RevealedToken created={revealed} onDismiss={() => setRevealed(null)} />}

      <form onSubmit={submit} className="flex flex-wrap items-end gap-3 mb-6">
        <div className="flex-1 min-w-[200px]">
          <FormField label="Name" required>
            <Input
              value={name}
              onChange={e => setName(e.target.value)}
              placeholder={portal ? 'e.g. Intranet script' : 'e.g. Claude Code'}
              maxLength={100}
              data-testid="token-name-input"
            />
          </FormField>
        </div>
        <div>
          <FormField label="Expires">
            <Combobox
              value={String(expiryDays)}
              onChange={v => setExpiryDays(Number(v))}
              options={EXPIRY_OPTIONS.map(o => ({ value: String(o.days), label: o.label }))}
              className="w-32"
              data-testid="token-expiry-select"
            />
          </FormField>
        </div>
        <div>
          <FormField label="Access">
            <Combobox
              value={capability}
              onChange={v => setCapability(v as TokenCapability)}
              options={CAPABILITY_OPTIONS}
              className="w-40"
              data-testid="token-capability-select"
            />
          </FormField>
        </div>
        <Button type="submit" disabled={!name.trim() || createMut.isPending} data-testid="create-token-btn">
          {createMut.isPending ? 'Creating…' : 'Create access key'}
        </Button>
      </form>

      {isLoading ? (
        <LoadingPlaceholder size="sm" />
      ) : isError && !tokens ? (
        <LoadFailed what="access keys" error={error} onRetry={() => refetch()} />
      ) : !tokens?.length ? (
        <EmptyState message={portal ? 'No access keys yet.' : 'No MCP/API access keys created yet.'} />
      ) : (
        <div className={listTableClass}>
          <DataTable columns={TOKEN_COLUMNS} data={tokens} meta={tokenMeta}
            rowTestId={t => `token-row-${t.id}`} />
        </div>
      )}

      <ConfirmDialog
        open={revokeTarget !== null}
        onOpenChange={open => { if (!open) setRevokeTarget(null) }}
        title={`Revoke ${revokeTarget?.name ?? 'this access key'}?`}
        description="Tools and scripts that use this key stop working at once. This cannot be undone."
        actionLabel="Revoke"
        variant="destructive"
        onConfirm={() => {
          if (revokeTarget) revokeMut.mutate(revokeTarget.id)
          setRevokeTarget(null)
        }}
        testId="revoke-token-confirm"
      />
    </SlimCollapsibleSection>
  )
}

/**
 * The one-time reveal. Styled as a prominent callout because the secret is
 * genuinely unrecoverable once dismissed.
 */
function RevealedToken({ created, onDismiss }: { created: CreatedAPIToken; onDismiss: () => void }) {
  return (
    <Alert
      tone="warning"
      data-testid="revealed-token"
      className="mb-6"
      title="Copy your access key now — it won't be shown again."
    >
      <div className="mt-2 flex items-center gap-2">
        <code className="flex-1 min-w-0 overflow-x-auto rounded border border-border bg-background px-3 py-2 text-xs text-foreground">
          {created.token}
        </code>
        <CopyLinkButton
          url={created.token}
          iconOnly
          icon={Copy}
          label="Copy token"
          toastMessage="Copied to clipboard"
          errorMessage="Could not copy — select the access key and copy it manually"
          data-testid="copy-token-btn"
        />
      </div>
      <div className="mt-3 flex justify-end">
        <Button variant="ghost" size="sm" onClick={onDismiss} data-testid="dismiss-token-btn">
          Done
        </Button>
      </div>
    </Alert>
  )
}

interface TokenTableMeta extends Record<string, unknown> {
  busy: boolean
  onRevoke: (token: APIToken) => void
}

const metaOf = (table: Table<APIToken>) => tableMeta<TokenTableMeta, APIToken>(table)

/** The key's state, and the date it changed or will change. */
function TokenStatus({ token }: { token: APIToken }) {
  const revoked = token.revoked_at !== null
  const expired = !revoked && new Date(token.expires_at) < new Date()
  return (
    <span className="flex flex-col items-start gap-0.5">
      {revoked ? <Chip size="small">Revoked</Chip>
        : expired ? <Chip color="yellow" size="small">Expired</Chip>
          : <Chip color="green" size="small">Active</Chip>}
      <span className="text-xs text-muted-foreground" data-testid={`token-status-date-${token.id}`}>
        {revoked ? 'Revoked' : expired ? 'Expired' : 'Expires'} {formatDate(token.revoked_at ?? token.expires_at)}
      </span>
    </span>
  )
}

const TOKEN_COLUMNS: ColumnDef<APIToken>[] = [
  {
    id: 'name',
    header: 'Name',
    cell: ({ row: { original: t } }) => (
      <div className="flex min-w-0 flex-col">
        <span className="truncate font-medium">{t.name}</span>
        <span className="truncate text-xs text-muted-foreground">
          <code>{t.prefix}…</code>{t.user_email ? <> · {t.user_email}</> : null}
        </span>
      </div>
    ),
  },
  { id: 'access', header: 'Access', size: 150, cell: ({ row: { original: t } }) => <AccessChip write={t.capability === 'write'} /> },
  { id: 'status', header: 'Status', size: 150, cell: ({ row: { original: t } }) => <TokenStatus token={t} /> },
  { id: 'last_used', header: 'Last used', size: 120, cell: ({ row: { original: t } }) => <ListDate value={t.last_used_at} /> },
  {
    id: 'actions',
    header: '',
    size: 56,
    cell: ({ row: { original: t }, table }) => {
      const m = metaOf(table)
      return (
        <div className="flex justify-end">
          {/* A revoked key keeps the slot empty, so the column stays put. */}
          {t.revoked_at !== null ? <RowActionSlot /> : (
            <RowDeleteAction label={`Revoke ${t.name}`} tooltip="Revoke" disabled={m.busy}
              testId={`revoke-token-${t.id}`} onClick={() => m.onRevoke(t)} />
          )}
        </div>
      )
    },
  },
]
