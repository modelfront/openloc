import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'

import { listClientAssignCandidates } from '../../api'
import { candidateLine, verdictLine } from '../../lib/assign-candidate'
import { queryKeys } from '../../lib/query-keys'
import { roleLabel } from '../../lib/roles'
import { Button } from '@/components/ui/button'
import { LanguagePair } from '@/components/ui/language-code'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import type { AssignPick } from './AssignConfirmDialog'

/** The tasks one candidates request judges; the server checks the rest on assign. */
const MAX_JUDGED_TASKS = 200

interface Props {
  disabled: boolean
  /** Why the menu is off, shown on hover. */
  disabledReason?: string
  pending: boolean
  /** The selected tasks the menu judges the candidates on. */
  taskIds: number[]
  /** A name was picked; the bar confirms before anything is written. */
  onAssign: (pick: AssignPick) => void
  /** Offer the org's members only: a filtered view's task goes to a person. */
  membersOnly?: boolean
}

/**
 * The task matrix's Assign menu: the org's members in the server's order
 * (best match for the selected tasks first), then its vendor organizations,
 * each judged on the selected tasks. A member who may take them shows how
 * they fit; someone whose language
 * pairs, steps or domains refuse a task is greyed out with the reason; a
 * vendor org none of whose people has a pair stays open with a note. A
 * vendor takes the tasks into its queue and its admins give them to their own
 * people. The search box at the top narrows both lists by name. Picking a
 * name only opens the confirmation. Managers only (the bar mounts it for them).
 */
export function BulkAssignMenu({ disabled, disabledReason, pending, taskIds, onAssign, membersOnly = false }: Props) {
  const judged = taskIds.slice(0, MAX_JUDGED_TASKS)
  // Judged only while the menu is open: ticking tasks asks nothing.
  const [open, setOpen] = useState(false)
  const { data, isPending, isFetching, isError, refetch } = useQuery({
    queryKey: queryKeys.assignCandidates.tasks(judged),
    queryFn: () => listClientAssignCandidates(judged),
    enabled: open && judged.length > 0,
  })
  const members = data?.members ?? []
  const vendors = membersOnly ? [] : data?.vendor_orgs ?? []
  // A retry over cached candidates stays in error while it runs: it shows loading, not the error.
  const loading = isPending || (isError && isFetching)
  const status = loading ? (
    <span data-testid="bulk-assign-loading">Loading…</span>
  ) : isError ? (
    <span className="flex items-center justify-between gap-2">
      <span data-testid="bulk-assign-error">Could not load who may take these tasks.</span>
      <Button variant="outline" size="xs" className="shrink-0" onClick={() => void refetch()} data-testid="bulk-assign-retry">Try again</Button>
    </span>
  ) : undefined

  return (
    <DropdownMenu searchable open={open} onOpenChange={setOpen}>
      <DropdownMenuTrigger
        render={
          <Button variant="outline" size="xs" disabled={disabled} disabledReason={disabledReason} data-testid="bulk-assign-btn">
            {pending ? 'Assigning…' : 'Assign'}
          </Button>
        }
      />
      {/* A fixed width: sized to its rows, the menu would change width with every letter typed. */}
      <DropdownMenuContent
        className="w-80"
        data-testid="bulk-assign-menu"
        status={status}
        // Until the names have loaded, the status says why the list is empty.
        empty={data ? undefined : null}
      >
        {members.map(m => (
          <DropdownMenuItem
            key={m.id}
            label={m.name}
            disabled={!m.qualified}
            description={candidateLine(m)}
            onClick={() => onAssign({ to: { user_id: m.id }, name: m.name, detail: roleLabel(m.role) })}
            data-testid={`bulk-assign-user-${m.id}`}
          >
            <span className="truncate">{m.name}</span>
            <span className="ml-auto text-xs font-normal text-gray-400">{roleLabel(m.role)}</span>
          </DropdownMenuItem>
        ))}
        {data && members.length === 0 && <DropdownMenuItem disabled>No members</DropdownMenuItem>}
        {/* The line is inside the group, so it leaves with the group when a search matches no vendor. */}
        {vendors.length > 0 && (
          <DropdownMenuGroup>
            <DropdownMenuSeparator />
            <DropdownMenuLabel>Vendors</DropdownMenuLabel>
            {vendors.map(v => (
              <DropdownMenuItem
                key={v.id}
                label={v.name}
                disabled={!v.qualified}
                description={verdictLine(v)}
                onClick={() => onAssign({ to: { vendor_org_id: v.id }, name: v.name, detail: 'Vendor' })}
                data-testid={`bulk-assign-vendor-${v.id}`}
              >
                <span className="truncate">{v.name}</span>
                <span className="ml-auto flex min-w-0 items-center gap-2 truncate pl-3 font-normal text-gray-400">
                  {v.language_pairs.slice(0, 2).map(p => (
                    <LanguagePair key={`${p.source_lang}|${p.target_lang}`} source={p.source_lang} targets={p.target_lang} />
                  ))}
                  {v.language_pairs.length > 2 && <span className="text-xs">+{v.language_pairs.length - 2}</span>}
                </span>
              </DropdownMenuItem>
            ))}
          </DropdownMenuGroup>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
