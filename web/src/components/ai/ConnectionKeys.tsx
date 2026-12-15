import { useCallback, useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import {
  createVendorToken, updateVendorToken, deleteVendorToken, listEnginesUsingKey, getStoreTermsStatus, storeTermsPending,
  type AIKeyPurpose, type AIProviderId, type AIVendorToken, type VendorTokenInput, type KeyEngine,
} from '../../api'
import { aiKeyChangeKeys, queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import ConfirmDialog from '../ConfirmDialog'
import { AttachKeyDialog } from './AttachKeyDialog'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { DeleteButton } from '@/components/ui/delete-button'
import { Input } from '@/components/ui/input'
import { FormField } from '@/components/ui/form-field'
import { ProviderIcon } from './ProviderIcon'
import { Chip, chipTextClass } from '@/components/ui/chip'
import { keyPlaceholder } from './vendor-catalog'
import { listRowClass } from '@/components/list/list-row'
import { rowButtonProps } from '@/components/list/row-button'
import { cn } from '@/lib/utils'
import { serverFieldError } from '@/lib/server-field-error'
import { StoreTermsConsent } from '@/components/store-terms/StoreTermsConsent'

export type TokenEntry = { provider: AIProviderId; token: AIVendorToken }

// The keys for ONE connection. Sits under that connection's endpoint form, so a
// row does not have to say which connection it belongs to — the panel it is in
// already answers that. `readOnly` lists the keys without add, edit or remove.
export function ConnectionKeys({ provider, purpose = 'engine', keyLabel, licenseKeyLabel, entries, ensureConnectionId, readOnly = false, addDisabledReason }: {
  provider: AIProviderId
  /** Which keys this list holds: the engines' or the assistant's. */
  purpose?: AIKeyPurpose
  /** The key field's label, when the provider names it (an extension's manifest). */
  keyLabel?: string
  /** Set when the extension asks for a license key: that field's label. */
  licenseKeyLabel?: string
  entries: TokenEntry[]
  /** Resolves the connection to attach to, creating the row if needed. */
  ensureConnectionId: () => Promise<number>
  readOnly?: boolean
  /** Why a key cannot be added yet (an endpoint still to save); undefined = it can. */
  addDisabledReason?: string
}) {
  const [showCreate, setShowCreate] = useState(false)
  const [editingId, setEditingId] = useState<number | null>(null)
  const [deleteTarget, setDeleteTarget] = useState<TokenEntry | null>(null)
  const [attachFor, setAttachFor] = useState<AIVendorToken | null>(null)
  const closeAttach = useCallback(() => setAttachFor(null), [])
  const { data: enginesUsing } = useQuery({
    queryKey: queryKeys.aiVendors.enginesUsing(deleteTarget?.provider ?? '', deleteTarget?.token.id ?? 0),
    queryFn: () => listEnginesUsingKey(deleteTarget!.provider, deleteTarget!.token.id),
    // An assistant key runs no engine.
    enabled: !!deleteTarget && purpose === 'engine',
  })

  // The organization's first key for a pre-installed integration carries
  // the yes to the Store Terms.
  const { data: storeTerms } = useQuery({
    queryKey: queryKeys.storeTerms, queryFn: getStoreTermsStatus, enabled: showCreate,
  })
  const termsMarkdown = storeTermsPending(storeTerms) && storeTerms.preinstalled.includes(provider) ? storeTerms.markdown : undefined

  const createMut = useMutationWithToast({
    // Two calls, deliberately: a key needs a connection to hang off, and for a
    // provider being set up for the first time that row does not exist yet. If the
    // key is rejected the empty connection survives — harmless, since a
    // connection with no key is invisible and reusable.
    mutationFn: async (input: VendorTokenInput) => {
      const connectionId = await ensureConnectionId()
      return createVendorToken(provider, { ...input, connection_id: connectionId, purpose })
    },
    // The form shows the error under the field it belongs to.
    successMessage: 'Key added', errorToast: false,
    invalidateKeys: [...aiKeyChangeKeys, queryKeys.storeTerms],
    // A new engine key offers the engines that have no key; an assistant key
    // has none to offer.
    onSuccess: token => { setShowCreate(false); if (purpose === 'engine') setAttachFor(token) },
  })
  const updateMut = useMutationWithToast({
    mutationFn: ({ provider, id, input }: { provider: AIProviderId; id: number; input: VendorTokenInput }) =>
      updateVendorToken(provider, id, input),
    successMessage: 'Key updated', errorToast: false,
    invalidateKeys: [...aiKeyChangeKeys], onSuccess: () => setEditingId(null),
  })
  const deleteMut = useMutationWithToast({
    mutationFn: ({ provider, id }: { provider: AIProviderId; id: number }) => deleteVendorToken(provider, id),
    successMessage: 'Key removed', errorMessage: 'Delete failed',
    invalidateKeys: [...aiKeyChangeKeys], onSuccess: () => setDeleteTarget(null),
  })

  return (
    <div className="space-y-1" data-testid="ai-tokens">
      <div className="flex items-center justify-between gap-3">
        <span className="text-xs font-medium uppercase tracking-wide text-muted-foreground">
          Keys
        </span>
        {!showCreate && !readOnly && (
          <Button variant="outline" size="xs" onClick={() => { createMut.reset(); setShowCreate(true) }} startIcon={<Plus />} data-testid="ai-token-add"
            disabled={!!addDisabledReason} disabledReason={addDisabledReason}>
            Add key
          </Button>
        )}
      </div>

      {showCreate && (
        <TokenForm
          provider={provider}
          keyLabel={keyLabel}
          licenseKeyLabel={licenseKeyLabel}
          termsMarkdown={termsMarkdown}
          onSubmit={input => createMut.mutate(input)}
          onCancel={() => setShowCreate(false)}
          isPending={createMut.isPending}
          serverError={createMut.error}
        />
      )}

      {entries.length === 0 && !showCreate && (
        <p className="py-1 text-sm text-muted-foreground">No API keys yet.</p>
      )}

      {entries.map(({ provider, token }) =>
        editingId === token.id ? (
          <TokenForm
            key={token.id}
            provider={provider}
            keyLabel={keyLabel}
            licenseKeyLabel={licenseKeyLabel}
            initial={token}
            onSubmit={input => updateMut.mutate({ provider, id: token.id, input })}
            onCancel={() => setEditingId(null)}
            isPending={updateMut.isPending}
            serverError={updateMut.error}
          />
        ) : readOnly ? (
          <div key={token.id} className={cn(listRowClass, 'cursor-default')} data-testid={`ai-token-row-${token.id}`}>
            <TokenSummary provider={provider} token={token} />
          </div>
        ) : (
          <div
            key={token.id}
            className={cn(listRowClass, 'cursor-pointer transition-colors hover:bg-muted')}
            {...rowButtonProps(() => { updateMut.reset(); setEditingId(token.id) })}
            data-testid={`ai-token-row-${token.id}`}
          >
            <TokenSummary provider={provider} token={token} />
            <DeleteButton size="icon-xs" className="shrink-0"
              aria-label="Remove" tooltip="Remove"
              onClick={e => { e.stopPropagation(); setDeleteTarget({ provider, token }) }}
            />
          </div>
        ),
      )}

      {attachFor && <AttachKeyDialog provider={provider} token={attachFor} onClose={closeAttach} />}
      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={open => !open && setDeleteTarget(null)}
        title={`Remove key "${deleteTarget?.token.name}"?`}
        description={purpose === 'assistant'
          ? 'The assistant stops answering with this key. Without another assistant key, it cannot answer at all.'
          : deleteKeyDescription(enginesUsing)}
        details={purpose === 'assistant' ? undefined : <DeleteKeyEngineList engines={enginesUsing} />}
        onConfirm={() => deleteTarget && deleteMut.mutate({ provider: deleteTarget.provider, id: deleteTarget.token.id })}
      />
    </div>
  )
}

// A key's name, its last four characters, and whether the provider refused it.
function TokenSummary({ provider, token }: TokenEntry) {
  return (
    <span className="flex min-w-0 items-center gap-2 truncate">
      <ProviderIcon provider={provider} className="size-4 shrink-0 rounded text-[9px]" />
      <span className="truncate text-sm font-medium text-gray-900 dark:text-gray-100">{token.name}</span>
      {token.key_last4 && (
        <span className="truncate text-xs text-muted-foreground">••••{token.key_last4}</span>
      )}
      {token.rejected_at && (
        <>
          <Chip color="red" className="shrink-0" data-testid={`ai-token-rejected-${token.id}`}>Rejected</Chip>
          <span className={cn('truncate text-xs', chipTextClass('red'))}>{token.rejected_reason}</span>
        </>
      )}
    </span>
  )
}

// The delete confirmation counts the engines that lose the key and lists up
// to three of them; long engine names would bury the count otherwise.
const NAMED_ENGINES = 3
const KEPT = 'Their settings and routes are kept.'

function deleteKeyDescription(engines: KeyEngine[] | undefined): string {
  if (!engines?.length) return `Any engine using this key will stop translating until you point it at another one. ${KEPT}`
  if (engines.length === 1) return `The engine "${engines[0].name}" uses this key and will stop working until it gets another one. Its settings and routes are kept.`
  return `${engines.length} engines use this key and will stop working until they get another one:`
}

function DeleteKeyEngineList({ engines }: { engines: KeyEngine[] | undefined }) {
  if (!engines || engines.length < 2) return null
  const rest = engines.length - NAMED_ENGINES
  return (
    <>
      <ul className="list-disc space-y-0.5 pl-5" data-testid="delete-key-engines">
        {engines.slice(0, NAMED_ENGINES).map(e => <li key={`${e.kind}:${e.id}`}>{e.name}</li>)}
        {rest > 0 && <li>and {rest} more</li>}
      </ul>
      <p className="mt-2">{KEPT}</p>
    </>
  )
}

// The key editor. There is no provider field: a key authenticates ONE
// connection, and the connection already knows its provider — asking again would
// let the two disagree.
function TokenForm({ provider, keyLabel = 'API key', licenseKeyLabel, termsMarkdown, initial, onSubmit, onCancel, isPending, serverError }: {
  /** From the panel: decides the key field's placeholder. */
  provider: AIProviderId
  keyLabel?: string
  licenseKeyLabel?: string
  /** Set when this key must carry the yes to the Store Terms: their text. */
  termsMarkdown?: string
  initial?: AIVendorToken
  onSubmit: (input: VendorTokenInput) => void
  onCancel: () => void
  isPending: boolean
  /** The last save's error, shown under the field the server named. */
  serverError?: Error | null
}) {
  const schema = z.object({ name: z.string(), api_key: z.string(), license_key: z.string() })
  const { register, handleSubmit, setError, formState: { errors, isDirty } } = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: initial?.name ?? '',
      api_key: '',
      license_key: '',
    },
  })
  const [acceptTerms, setAcceptTerms] = useState(false)
  const fieldError = serverFieldError(serverError)
  const termsError = fieldError?.field === 'accept_store_terms' ? fieldError.message : undefined
  useEffect(() => {
    const e = serverFieldError(serverError)
    if (!e || e.field === 'accept_store_terms') return
    if (e.field === 'name' || e.field === 'api_key' || e.field === 'license_key') setError(e.field, { type: 'server', message: e.message })
    else setError('root.server', { type: 'server', message: e.message })
  }, [serverError, setError])
  return (
    <form
      // Neither the provider NOR the connection is asked for: the panel this
      // form lives in is one connection of one provider, so both are already
      // decided by the tile that was clicked. Re-asking after the choice reads as
      // if the click did not register. The caller supplies the row — creating it first if the
      // provider has none yet.
      onSubmit={handleSubmit(d =>
        onSubmit({
          name: d.name.trim() || 'Default',
          api_key: d.api_key.trim(),
          // Write-only: a blank field keeps the saved license key.
          ...(licenseKeyLabel && d.license_key.trim() ? { license_key: d.license_key.trim() } : {}),
          ...(termsMarkdown ? { accept_store_terms: acceptTerms } : {}),
        }),
      )}
      className="rounded-md border border-border bg-card p-2.5 space-y-2"
      data-testid="ai-token-form"
    >
      <div className="flex gap-2">
        {/* The only way to say which key is which — and on an MT vendor it is
            what the MT engine form's key picker lists. A blank name becomes
            "Default" server-side. */}
        <FormField label="Name" className="w-56 shrink-0" error={errors.name?.message}><Input {...register('name')} placeholder="Default" /></FormField>
        <FormField label={initial ? `${keyLabel} (blank keeps current)` : keyLabel} required={!initial} className="flex-1" error={errors.api_key?.message}>
          <Input
            {...register('api_key')}
            type="password"
            placeholder={initial?.key_last4 ? `••••••••${initial.key_last4}` : keyPlaceholder(provider)}
            autoComplete="off"
            data-testid="ai-token-api-key"
          />
        </FormField>
      </div>
      {licenseKeyLabel && (
        <FormField
          label={initial?.has_license_key ? `${licenseKeyLabel} (blank keeps current)` : licenseKeyLabel}
          error={errors.license_key?.message}
        >
          <Input
            {...register('license_key')}
            type="password"
            placeholder={initial?.has_license_key ? 'Saved' : ''}
            autoComplete="off"
            data-testid="ai-token-license-key"
          />
        </FormField>
      )}
      {termsMarkdown && (
        <StoreTermsConsent markdown={termsMarkdown} checked={acceptTerms} onChange={setAcceptTerms} error={termsError} />
      )}
      {errors.root?.server && (
        <p role="alert" className="text-xs text-red-500 dark:text-red-400">{errors.root.server.message}</p>
      )}
      <div className="flex justify-end gap-2">
        <Button type="button" variant="outline" size="sm" onClick={onCancel}>Cancel</Button>
        <Button
          type="submit"
          size="sm"
          disabled={isPending || (!!initial && !isDirty) || (!!termsMarkdown && !acceptTerms)}
          disabledReason={initial && !isDirty ? NOTHING_CHANGED_REASON : termsMarkdown && !acceptTerms ? 'Accept the Store Terms first.' : undefined}
        >
          {isPending ? 'Saving…' : initial ? 'Update' : 'Add'}
        </Button>
      </div>
    </form>
  )
}
