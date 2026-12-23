import { useState } from 'react'
import { Check, Plus } from 'lucide-react'
import type { IntegrationRow } from '@/lib/integrations'
import { ProviderIcon, integrationIconURL } from '@/components/ai/ProviderIcon'
import { Button } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { ExtensionTierChip, PreinstalledChip } from '@/components/ui/chip-presets'
import { CatalogueList, CatalogueRow, ExtensionMark } from '@/components/extensions/CatalogueRow'
import { IntegrationTypeChips } from '@/components/extensions/IntegrationTypeChips'
import { RowDeleteAction } from '@/components/list/RowAction'
import { RemoveIntegrationDialog, useAddIntegration } from './RemoveIntegrationDialog'
import { ADMIN_ONLY_REASON } from './useIntegrations'

export const integrationPath = (id: string) => `/integrations/${encodeURIComponent(id)}`

/**
 * An integration's logo, the Store's, through the server's icon address: a
 * provider's and an added extension's (the copy in its zip when the Store is
 * out of reach, and for a zip the Store never saw), and the newest version's
 * for one not added.
 */
export function IntegrationMark({ row }: { row: Pick<IntegrationRow, 'id' | 'name' | 'builtIn' | 'provider' | 'extId' | 'updatedAt'> }) {
  if (row.builtIn || row.provider) return <ProviderIcon provider={row.provider ?? row.id} version={row.updatedAt} className="size-9 rounded-lg text-sm" />
  if (row.extId) return <ExtensionMark id={row.id} name={row.name} src={integrationIconURL(row.extId, false, row.updatedAt)} retrySrc={integrationIconURL(row.extId, true, row.updatedAt)} />
  return <ExtensionMark id={row.id} name={row.name} src={integrationIconURL(row.id)} />
}

/** The chip that says the organization uses an integration. */
export function AddedChip() {
  return <Chip color="green" icon={<Check />} data-testid="integration-added">Added</Chip>
}

/** In place of Add: the Store's version needs a newer OpenLoc. The hint says both SDK levels. */
export function NeedsNewerChip({ hint }: { hint: string }) {
  return <Chip tooltip={hint} data-testid="integration-needs-newer">Needs newer OpenLoc</Chip>
}

/**
 * The flat list: logo, name, type, Custom or Pre-installed, status, then Added
 * or the way to get it. A Store row this server cannot run is grey, with a chip
 * that says it needs a newer OpenLoc instead of Add. A row opens the
 * integration's own page, which has its keys or repos and all its trust chips.
 * Add on a Store row adds it at once, in place (owner/admin; disabled with the
 * reason for a project manager).
 * With `canWrite` an added extension also has Remove at the end of its row,
 * behind a confirmation that says what removing does; the providers OpenLoc
 * comes with have none.
 */
export function IntegrationList({ rows, canWrite = false, instances }: {
  rows: IntegrationRow[]
  canWrite?: boolean
  /** How many repos or sources each content connector has, by id. */
  instances?: ReadonlyMap<string, number>
}) {
  const [removing, setRemoving] = useState<IntegrationRow | null>(null)
  const add = useAddIntegration()
  return (
    <>
      <CatalogueList data-testid="integrations-list" data-guide="integrations.list">
        {rows.map(row => (
          <CatalogueRow
            key={row.id}
            id={row.id}
            name={row.name}
            to={integrationPath(row.id)}
            testId="integration-row"
            data-integration={row.id}
            muted={!row.added && !!row.heldBack}
            mark={<IntegrationMark row={row} />}
            chips={<IntegrationTypeChips types={row.types} />}
            subChips={<>
              {row.tier === 'sideloaded' && <ExtensionTierChip tier="sideloaded" />}
              {row.preinstalled && <PreinstalledChip />}
              {row.status && <Chip color={row.status.color} tooltip={row.status.hint} data-testid="integration-status">{row.status.label}</Chip>}
            </>}
            action={row.added ? <AddedChip /> : row.heldBack ? <NeedsNewerChip hint={row.heldBack.hint} /> : row.storeApp ? (
              <Button variant="outline" size="sm" startIcon={<Plus />} aria-label={`Add ${row.name}`}
                loading={add.isPending && add.variables?.id === row.id} onClick={() => add.mutate(row)}
                disabled={!canWrite} disabledReason={canWrite ? undefined : ADMIN_ONLY_REASON} data-testid="integration-add">
                Add
              </Button>
            ) : null}
            // The slot stays on every row so the columns line up.
            trailing={canWrite ? (row.added && row.extId ? (
              <RowDeleteAction label={`Remove ${row.name}`} tooltip="Remove" onClick={() => setRemoving(row)}
                testId="integration-remove" />
            ) : null) : undefined}
          />
        ))}
      </CatalogueList>
      {/* Outside the rows: a click inside the dialog must not open a row. */}
      <RemoveIntegrationDialog row={removing} instances={removing ? instances?.get(removing.id) ?? 0 : 0}
        onClose={() => setRemoving(null)} />
    </>
  )
}
