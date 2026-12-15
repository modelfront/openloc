import { ArrowDownToLine, Check, Copy } from 'lucide-react'
import type { TMConflictResolution, TMConflictTarget, TMImportConflict } from '@/api/tm-conflicts'
import type { ColumnDef } from '@/components/ui/data-table'
import { LanguagePair } from '@/components/ui/language-code'
import { OptionsMenu, type MenuOption } from '@/components/ui/options-menu'
import { tmStampText } from '@/lib/tm-entry-stamps'

/** The three decisions, as every control of the review names them. */
const RESOLUTION_OPTIONS: MenuOption<TMConflictResolution>[] = [
  { id: 'keep_existing', label: 'Keep existing', hint: 'The entry stays as it is', icon: Check },
  { id: 'take_incoming', label: 'Take incoming', hint: 'The entry gets the imported translation', icon: ArrowDownToLine },
  { id: 'keep_both', label: 'Keep both', hint: 'The imported translation becomes another entry', icon: Copy },
]

/** The decisions as a menu's options, with test ids under one prefix. */
export const resolutionOptions = (testIdPrefix: string): MenuOption<TMConflictResolution>[] =>
  RESOLUTION_OPTIONS.map(o => ({ ...o, testId: `${testIdPrefix}-${o.id}` }))

/** What the cells read from the table's meta. */
export interface ConflictTableMeta {
  decide: (id: number, resolution: TMConflictResolution) => void
  busy: boolean
}

const metaOf = (m: unknown) => m as ConflictTableMeta

/** One side of a conflict: its translation, then when it was changed and by whom. */
function Side({ target, testId }: { target: TMConflictTarget; testId: string }) {
  const by = tmStampText(target.date, target.by)
  return (
    <div data-testid={testId}>
      <div className="whitespace-pre-wrap wrap-anywhere">{target.text}</div>
      <div className="mt-0.5 text-xs text-muted-foreground">{by}</div>
    </div>
  )
}

export const CONFLICT_COLUMNS: ColumnDef<TMImportConflict>[] = [
  {
    id: 'source',
    header: 'Source',
    cell: ({ row }) => (
      <div>
        <div className="whitespace-pre-wrap wrap-anywhere">{row.original.source_text}</div>
        <LanguagePair source={row.original.source_language} targets={[row.original.target_language]} className="mt-0.5" />
      </div>
    ),
  },
  {
    id: 'existing',
    header: 'Existing translation',
    cell: ({ row }) => row.original.existing
      ? <Side target={row.original.existing} testId="tm-conflict-existing" />
      : <span className="text-muted-foreground" data-testid="tm-conflict-existing">The entry is gone. Taking the incoming translation adds it again.</span>,
  },
  {
    id: 'incoming',
    header: 'Incoming translation',
    cell: ({ row }) => (
      <div>
        <Side target={row.original.incoming} testId="tm-conflict-incoming" />
        {row.original.file_name && (
          <div className="text-xs text-muted-foreground wrap-anywhere">{row.original.file_name}</div>
        )}
      </div>
    ),
  },
  {
    id: 'decide',
    size: 110,
    header: '',
    cell: ({ row, table }) => {
      const m = metaOf(table.options.meta)
      return (
        <OptionsMenu
          icon={Check}
          label="Decide"
          options={resolutionOptions('tm-conflict-decide')}
          onSelect={res => m.decide(row.original.id, res)}
          disabled={m.busy}
          ariaLabel={`Decide the conflict on ${row.original.source_text}`}
          testId="tm-conflict-decide"
        />
      )
    },
  },
]
