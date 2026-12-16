import { useCallback, useEffect, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { useQuery } from '@tanstack/react-query'
import { BarChart3, Plus } from 'lucide-react'
import {
  createVendorToken, deleteVendorToken, listEnginesUsingKey, getStoreTermsStatus, storeTermsPending, listAIKeyUsage,
  type AIKeyPurpose, type AIKeyUsage, type AIModel, type AIProviderId, type AIVendorToken, type VendorTokenInput, type KeyEngine,
} from '../../api'
import { aiKeyChangeKeys, queryKeys } from '../../lib/query-keys'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import ConfirmDialog from '../ConfirmDialog'
import { AttachKeyDialog } from './AttachKeyDialog'
import { KeyLimitChip, KeyLimitForm } from './KeyLimit'
import { RowAction } from '@/components/list/RowAction'
import { Button } from '@/components/ui/button'
import { DeleteButton } from '@/components/ui/delete-button'
import { Input } from '@/components/ui/input'
import { FormField } from '@/components/ui/form-field'
import { ProviderIcon } from './ProviderIcon'
import { Chip, chipTextClass } from '@/components/ui/chip'
import { keyPlaceholder } from './vendor-catalog'
import { listRowClass } from '@/components/list/list-row'
import { cn } from '@/lib/utils'
import { TruncatedText } from '@/components/ui/truncated-text'
import { serverFieldError } from '@/lib/server-field-error'
import { StoreTermsConsent } from '@/components/store-terms/StoreTermsConsent'

export type TokenEntry = { provider: AIProviderId; token: AIVendorToken }

// The keys for ONE connection. Sits under that connection's endpoint form, so a
// row does not have to say which connection it belongs to — the panel it is in
// already answers that. A key is never edited in place: to change one,
// remove it and add a new one. `readOnly` lists the keys without add or remove.
export function ConnectionKeys({ provider, purpose = 'engine', keyLabel, licenseKeyLabel, entries, models = [], ensureConnectionId, readOnly = false, addDisabledReason, onShowUsage }: {
  provider: AIProviderId
  /** Which keys this list holds: the engines' or the assistant's. */
  purpose?: AIKeyPurpose
  /** The key field's label, when the provider names it (an extension's manifest). */
  keyLabel?: string
  /** Set when the extension asks for a license key: that field's label. */
  licenseKeyLabel?: string
  entries: TokenEntry[]
  /** The provider's models: the limit form lists them for limits per model. */
  models?: AIModel[]
  /** Resolves the connection to attach to, creating the row if needed. */
  ensureConnectionId: () => Promise<number>
  readOnly?: boolean
  /** Why a key cannot be added yet (an endpoint still to save); undefined = it can. */
  addDisabledReason?: string
  /** A key row's chart button: shows that key in the Usage section. */
  onShowUsage?: (tokenId: number) => void
}) {
  const [showCreate, setShowCreate] = useState(false)
  const [deleteTarget, setDeleteTarget] = useState<TokenEntry | null>(null)
  const [attachFor, setAttachFor] = useState<AIVendorToken | null>(null)
  const closeAttach = useCallback(() => setAttachFor(null), [])
  // A language model key's month against its limits; owner/admin only, and
  // only language model keys are listed.
  const { data: keyUsage } = useQuery({
    queryKey: queryKeys.aiVendors.keyUsage, queryFn: listAIKeyUsage, enabled: !readOnly,
  })
  const usageOf = (id: number): AIKeyUsage | undefined => keyUsage?.find(u => u.token_id === id)
  // Keys whose limit form is open; several may be open at once.
  const [limitOpen, setLimitOpen] = useState<ReadonlySet<number>>(new Set())
  const setLimitFormOpen = (id: number, open: boolean) => setLimitOpen(prev => {
    if (prev.has(id) === open) return prev
    const next = new Set(prev)
    if (open) next.add(id); else next.delete(id)
    return next
  })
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
        readOnly ? (
          <div key={token.id} className={cn(listRowClass, 'cursor-default')} data-testid={`ai-token-row-${token.id}`}>
            <TokenSummary provider={provider} token={token} />
          </div>
        ) : (
          <KeyRow
            key={token.id}
            provider={provider}
            token={token}
            usage={usageOf(token.id)}
            models={models}
            limitOpen={limitOpen.has(token.id)}
            onToggleLimit={() => setLimitFormOpen(token.id, !limitOpen.has(token.id))}
            onCloseLimit={() => setLimitFormOpen(token.id, false)}
            onShowUsage={onShowUsage}
            onDelete={() => setDeleteTarget({ provider, token })}
          />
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

/**
 * The limit chip expands the row: the key's line stays as it is and the limit
 * form sits under it, inside the same row, past a light divider.
 */
function KeyRow({ provider, token, usage, models, limitOpen, onToggleLimit, onCloseLimit, onShowUsage, onDelete }: TokenEntry & {
  usage: AIKeyUsage | undefined
  models: AIModel[]
  limitOpen: boolean
  onToggleLimit: () => void
  onCloseLimit: () => void
  onShowUsage?: (tokenId: number) => void
  onDelete: () => void
}) {
  const line = (
    <>
      <TokenSummary provider={provider} token={token} />
      {usage && <KeyLimitChip usage={usage} models={models} onClick={onToggleLimit} />}
      {onShowUsage && usage && (
        <RowAction label="Show usage" onClick={() => onShowUsage(token.id)} testId={`ai-token-usage-${token.id}`}>
          <BarChart3 />
        </RowAction>
      )}
      <DeleteButton size="icon-xs" className="shrink-0" aria-label="Remove" tooltip="Remove" onClick={onDelete} />
    </>
  )
  if (!limitOpen || !usage) {
    return <div className={cn(listRowClass, 'cursor-default')} data-testid={`ai-token-row-${token.id}`}>{line}</div>
  }
  return (
    <div className={cn(listRowClass, 'cursor-default flex-col items-stretch gap-2 py-2')} data-testid={`ai-token-row-${token.id}`}>
      <div className="flex min-h-8 items-center justify-between gap-4">{line}</div>
      <div className="border-t border-gray-200 pt-2 dark:border-gray-800" data-testid={`ai-token-limit-panel-${token.id}`}>
        <KeyLimitForm provider={provider} usage={usage} models={models} onDone={onCloseLimit} />
      </div>
    </div>
  )
}

// A key's name and whether the provider refused it.
function TokenSummary({ provider, token }: TokenEntry) {
  return (
    <span className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden">
      <ProviderIcon provider={provider} className="size-4 shrink-0 rounded text-[9px]" />
      <TruncatedText className="min-w-28 max-w-64 text-sm font-medium text-gray-900 dark:text-gray-100">{token.name}</TruncatedText>
      {token.rejected_at && (
        <>
          <Chip color="red" className="shrink-0" data-testid={`ai-token-rejected-${token.id}`}>Rejected</Chip>
          <TruncatedText className={cn('min-w-0 text-xs', chipTextClass('red'))}>{token.rejected_reason}</TruncatedText>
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

// The add-key form. There is no provider field: a key authenticates ONE
// connection, and the connection already knows its provider — asking again would
// let the two disagree.
function TokenForm({ provider, keyLabel = 'API key', licenseKeyLabel, termsMarkdown, onSubmit, onCancel, isPending, serverError }: {
  /** From the panel: decides the key field's placeholder. */
  provider: AIProviderId
  keyLabel?: string
  licenseKeyLabel?: string
  /** Set when this key must carry the yes to the Store Terms: their text. */
  termsMarkdown?: string
  onSubmit: (input: VendorTokenInput) => void
  onCancel: () => void
  isPending: boolean
  /** The last save's error, shown under the field the server named. */
  serverError?: Error | null
}) {
  const schema = z.object({ name: z.string(), api_key: z.string(), license_key: z.string() })
  const { register, handleSubmit, setError, formState: { errors } } = useForm<z.infer<typeof schema>>({
    resolver: zodResolver(schema),
    defaultValues: { name: '', api_key: '', license_key: '' },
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
        <FormField label={keyLabel} required className="flex-1" error={errors.api_key?.message}>
          <Input
            {...register('api_key')}
            type="password"
            placeholder={keyPlaceholder(provider)}
            autoComplete="off"
            data-testid="ai-token-api-key"
          />
        </FormField>
      </div>
      {licenseKeyLabel && (
        <FormField label={licenseKeyLabel} error={errors.license_key?.message}>
          <Input
            {...register('license_key')}
            type="password"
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
          disabled={isPending || (!!termsMarkdown && !acceptTerms)}
          disabledReason={termsMarkdown && !acceptTerms ? 'Accept the Store Terms first.' : undefined}
        >
          {isPending ? 'Saving…' : 'Add'}
        </Button>
      </div>
    </form>
  )
}
