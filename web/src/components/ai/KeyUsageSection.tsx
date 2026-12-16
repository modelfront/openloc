import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import {
  getAIKeyUsage,
  type AIKeyModelUsage, type AIKeyMonthUsage, type AIProviderId, type AIVendorToken,
} from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { formatMonth } from '@/lib/datetime-format'
import { Chip } from '@/components/ui/chip'
import { Combobox } from '@/components/ui/combobox'
import { DataTable } from '@/components/ui/data-table'
import { Progress } from '@/components/ui/progress'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { monthKey, usedTokens } from './KeyLimit'
import { IntegrationTypeChips } from '@/components/extensions/IntegrationTypeChips'
import type { IntegrationType } from '@/lib/integrations'

/** How many months back the usage can be read, this one included. */
const MONTHS = 12

/** One AI review call scores and post-edits, so its tokens are recorded under one purpose, `qe_ape`. */
const PURPOSE_TYPES: Record<string, IntegrationType[]> = {
  mt: ['mt'],
  qe_ape: ['qe', 'ape'],
  assistant: ['assistant'],
}

const NUMBER_CELL = { className: 'text-right tabular-nums' }

const COLUMNS: ColumnDef<AIKeyModelUsage>[] = [
  { accessorKey: 'model', header: 'Model', cell: ({ row }) => row.original.model || 'Unknown' },
  { accessorKey: 'purpose', header: 'Used for', size: 170, cell: ({ row }) => {
    const types = PURPOSE_TYPES[row.original.purpose]
    return types ? <span className="flex gap-1"><IntegrationTypeChips types={types} /></span> : 'Other'
  } },
  { id: 'tokens', header: 'Tokens', size: 150, meta: NUMBER_CELL, cell: ({ row }) => usedTokens(row.original).toLocaleString() },
]

const MONTH_OPTIONS = Array.from({ length: MONTHS }, (_, i) => monthKey(i))

/**
 * One language model key's tokens (input and output together) per model in a
 * UTC month, against its monthly limit, in its own box after the keys and
 * endpoint. The limit is set on the key's row. Owner/admin.
 */
export function KeyUsageSection({ provider, token, keys, onKeyChange }: {
  provider: AIProviderId
  token: AIVendorToken
  /** The keys that have usage, for the key picker in the heading. */
  keys: AIVendorToken[]
  onKeyChange: (tokenId: number) => void
}) {
  const [month, setMonth] = useState(MONTH_OPTIONS[0])
  const { data, isLoading, error, refetch } = useQuery({
    queryKey: queryKeys.aiVendors.keyMonthUsage(provider, token.id, month),
    queryFn: () => getAIKeyUsage(provider, token.id, month),
  })
  const thisMonth = month === MONTH_OPTIONS[0]
  return (
    <section aria-label="Usage" className="space-y-3 rounded-lg border border-border bg-muted p-3"
      data-key-usage={token.id} data-testid="key-usage-section">
      <div className="flex flex-wrap items-center gap-2">
        <span className="shrink-0 text-xs font-medium uppercase tracking-wide text-muted-foreground">Usage of key</span>
        <Combobox
          value={String(token.id)}
          onChange={v => onKeyChange(Number(v))}
          options={keys.map(k => ({ value: String(k.id), label: k.name }))}
          searchable={false}
          aria-label="Key"
          className="w-48"
          data-testid="key-usage-key"
        />
        <span className="shrink-0 text-xs font-medium uppercase tracking-wide text-muted-foreground">in</span>
        <Combobox
          value={month}
          onChange={setMonth}
          options={MONTH_OPTIONS.map(m => ({ value: m, label: formatMonth(m) }))}
          searchable={false}
          aria-label="Month"
          className="w-36"
          data-testid="key-usage-month"
        />
      </div>
      <p className="text-xs text-muted-foreground">
        Tokens the provider counted for this key, per UTC month. When a key reaches its monthly limit, OpenLoc stops its AI calls until the 1st.
        {provider.startsWith('ext:') && ' Only the tokens this integration reports count: a limit stops nothing if it reports none.'}
      </p>
      {isLoading ? <LoadingPlaceholder /> : error || !data ? (
        <LoadFailed what="usage" error={error} onRetry={() => refetch()} />
      ) : (
        <>
          <LimitBar usage={data} thisMonth={thisMonth} />
          {data.models.length === 0
            ? <p className="text-sm text-muted-foreground" data-testid="key-usage-empty">No tokens in {formatMonth(month)}.</p>
            : <DataTable columns={COLUMNS} data={data.models} rowTestId={m => `key-usage-${m.model}-${m.purpose}`} />}
        </>
      )}
    </section>
  )
}

/** The month's tokens, input and output together, against the key's limit. */
function LimitBar({ usage, thisMonth }: { usage: AIKeyMonthUsage; thisMonth: boolean }) {
  const used = usedTokens(usage)
  const limit = usage.tokens_limit
  return (
    <div className="space-y-1" data-testid="key-usage-totals">
      <div className="flex items-center justify-between gap-2 text-sm">
        <span className="font-medium">Tokens</span>
        <span className="inline-flex items-center gap-2 tabular-nums" data-testid="key-usage-tokens">
          {used.toLocaleString()}{limit ? ` of ${limit.toLocaleString()}` : ''}
          {thisMonth && limit && used >= limit && <Chip color="red">Limit reached</Chip>}
        </span>
      </div>
      {limit ? <Progress value={(used / limit) * 100} aria-label="Tokens used of the limit" /> : null}
    </div>
  )
}
