import { Fragment, useState, type ReactNode } from 'react'
import { useFieldArray, type Control, type FieldErrors, type UseFormRegister, type UseFormSetValue, type UseFormWatch } from 'react-hook-form'
import { Circle, CircleDot, Languages, Plus } from 'lucide-react'
import type { ColumnDef, Table } from '@tanstack/react-table'
import type { PortalEngine, PortalOrgSetup } from '@/api'
import { PORTAL_DOCS_PATH } from '@/lib/portal'
import { cn } from '@/lib/utils'
import { TextLink } from '@/components/ui/text-link'
import { TruncatedText } from '@/components/ui/truncated-text'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { EmptyState } from '@/components/layout/EmptyState'
import { AddItemButton } from '@/components/list/AddItemButton'
import { Button } from '@/components/ui/button'
import ConfirmDialog from '@/components/ConfirmDialog'
import { Chip, chipTextClass } from '@/components/ui/chip'
import { Hint } from '@/components/ui/tooltip'
import { LanguageCode, LanguagePair } from '@/components/ui/language-code'
import { OverflowChip, PortalKindChips } from '@/components/ui/chip-presets'
import { DataTable } from '@/components/ui/data-table'
import { RowAction, RowDeleteAction } from '@/components/list/RowAction'
import { useEngineCreateActions } from '@/hooks/useEngineCreateActions'
import { NOT_USABLE, NOT_USABLE_REASON, PortalSetupDialog } from './PortalSetupDialog'
import { EngineLogos } from '@/components/ai/EngineLogos'
import type { PortalSettingsForm } from './portal-settings-form'

/**
 * The Portal page's Settings tab: the setups the org offers in the portal,
 * each a template with a workflow under a name, one the default. One row per
 * setup: its name, template, who works on it (AI, Human or both), the logos
 * of its engines and its languages, with Make default and Remove as row actions. A click on a row
 * opens the setup in a window to edit it. The page saves each change on its
 * own; `status` says how that went. The template picker offers the templates
 * the server lists as candidates; a saved template that no longer qualifies
 * (its steps removed, its MT router taken off) keeps its name, marked so the
 * admin sees which setup the server will refuse.
 */
export function PortalSetupsCard({ ready, status, candidates, published, control, register, watch, setValue, errors }: {
  /** A setup is saved: the portal translates. */
  ready: boolean
  /** Saving, Saved, or what keeps the setups from saving. */
  status?: ReactNode
  candidates: PortalOrgSetup[]
  /** The setups as saved, with their template names. */
  published: PortalOrgSetup[]
  control: Control<PortalSettingsForm>
  register: UseFormRegister<PortalSettingsForm>
  watch: UseFormWatch<PortalSettingsForm>
  setValue: UseFormSetValue<PortalSettingsForm>
  errors: FieldErrors<PortalSettingsForm>
}) {
  const rows = useFieldArray({ control, name: 'org_setups' })
  const create = useEngineCreateActions()
  const values = watch('org_setups')
  // The setup open in the window, and the one whose removal waits for a yes.
  const [editing, setEditing] = useState<number | null>(null)
  // The window was opened by Add setup: it is titled New setup.
  const [adding, setAdding] = useState(false)
  const openSetup = (i: number) => { setAdding(false); setEditing(i) }
  const [removing, setRemoving] = useState<number | null>(null)
  const candidateIds = new Set(candidates.map(t => t.template_id))
  const stale = published.filter(p => !candidateIds.has(p.template_id))
  const allOptions = [
    ...candidates.map(t => ({ value: String(t.template_id), label: t.template_name ?? '', chip: t.kind ? <PortalKindChips kind={t.kind} automated={t.automated} /> : undefined })),
    ...stale.map(t => ({ value: String(t.template_id), label: t.template_name ?? '', chip: NOT_USABLE })),
  ]
  // A template is offered on one setup only: the others leave out what is picked.
  const optionsFor = (index: number) => {
    const taken = new Set(values.filter((_, i) => i !== index).map(v => v.template_id))
    return allOptions.filter(o => !taken.has(o.value))
  }
  // Picking a template names an unnamed setup after it.
  const pickTemplate = (index: number, id: string, onChange: (v: string) => void) => {
    onChange(id)
    if (!values[index]?.label.trim()) {
      const name = allOptions.find(o => o.value === id)?.label
      if (name) setValue(`org_setups.${index}.label`, name, { shouldDirty: true, shouldValidate: true })
    }
  }
  const makeDefault = (index: number) => values.forEach((_, i) =>
    setValue(`org_setups.${i}.is_default`, i === index, { shouldDirty: true, shouldValidate: true }))
  const add = () => {
    rows.append({ template_id: '', label: '', is_default: values.length === 0 })
    setAdding(true)
    setEditing(values.length)
  }
  const listError = errors.org_setups?.root?.message ?? errors.org_setups?.message
  const nameAt = (i: number) => values[i]?.label.trim() || 'New setup'
  const templateOf = (i: number) => candidates.find(t => String(t.template_id) === values[i]?.template_id)
  const staleOf = (i: number) => stale.find(t => String(t.template_id) === values[i]?.template_id)
  // The engines come with the setups as saved: a template just picked shows
  // its logos once it is saved.
  const enginesOf = (i: number) => published.find(p => String(p.template_id) === values[i]?.template_id)?.engines
  const open = editing != null && editing < rows.fields.length ? editing : null

  return (
    <SettingsCard
      title="Setups"
      icon={<Languages />}
      summary={ready ? undefined : 'Not set up yet'}
      action={rows.fields.length > 0 && <>
        {status}
        <Button variant="outline" size="sm" startIcon={<Plus />} onClick={add} data-testid="portal-org-setup-add">Add setup</Button>
      </>}
      description={<>
        What people pick when they translate in the portal.
        {' '}<TextLink to={`${PORTAL_DOCS_PATH}#portal-setups`} newTab>How setups work</TextLink>
      </>}
      flush
      data-testid="portal-org-setups"
    >
      <div data-field="org_setups">
        {rows.fields.length === 0 ? (
          <div className="space-y-2 px-3 pb-3">
            <EmptyState message={candidates.length === 0
              ? 'No template can be used for a setup yet. Create a template with a workflow on the Templates page.'
              : 'Add a setup to start translating.'} />
            <AddItemButton label="Add setup" onClick={add} testId="portal-org-setup-add" />
          </div>
        ) : (
          <DataTable
            columns={setupColumns}
            data={rows.fields.map((f, i): SetupRow => ({
              id: f.id, i, name: nameAt(i), isDefault: !!values[i]?.is_default, check: !!errors.org_setups?.[i],
              template: templateOf(i), old: staleOf(i), engines: enginesOf(i),
            }))}
            // A click on the row's own controls (the ⋯ menu) is left to them.
            onRowClick={(r, e) => { if (!(e.target as HTMLElement).closest('button, a, input')) openSetup(r.i) }}
            rowTestId={r => `portal-org-setup-item-${r.i}`}
            meta={{ open: openSetup, makeDefault, remove: setRemoving } satisfies SetupTableMeta}
            className="border-t"
          />
        )}
        {open != null && (
          <PortalSetupDialog
            key={rows.fields[open].id}
            index={open}
            isNew={adding}
            open
            onClose={() => {
              // A setup closed with nothing picked or typed has nothing to keep.
              if (!values[open]?.template_id && !values[open]?.label.trim()) rows.remove(open)
              setEditing(null)
            }}
            template={templateOf(open)}
            unusable={!!staleOf(open)}
            isDefault={!!values[open]?.is_default}
            options={optionsFor(open)}
            createActions={[create.template()]}
            control={control}
            register={register}
            errors={errors}
            status={status}
            onPickTemplate={pickTemplate}
            onMakeDefault={() => makeDefault(open)}
            onRemove={() => setRemoving(open)}
          />
        )}
        <ConfirmDialog
          open={removing != null}
          onOpenChange={o => { if (!o) setRemoving(null) }}
          title={`Remove ${removing != null ? nameAt(removing) : 'this setup'}?`}
          description="People can no longer pick it in the portal. Its template stays."
          actionLabel="Remove"
          onConfirm={() => {
            if (removing == null) return
            const wasDefault = values[removing]?.is_default
            rows.remove(removing)
            // A default stays: the first setup left takes it.
            if (wasDefault && values.length > 1) setValue('org_setups.0.is_default', true, { shouldDirty: true, shouldValidate: true })
            setEditing(null)
            setRemoving(null)
          }}
          testId="portal-org-setup-remove-confirm"
        />
        {listError && <p className={cn('px-3 pb-3 text-xs', chipTextClass('red'))} role="alert">{listError}</p>}
      </div>
    </SettingsCard>
  )
}

/** One setup as its row shows it. */
interface SetupRow {
  id: string
  i: number
  name: string
  isDefault: boolean
  /** The setup has a problem: nothing saves until it is fixed. */
  check: boolean
  template?: PortalOrgSetup
  /** Its saved template, no longer one a setup may use. */
  old?: PortalOrgSetup
  engines?: PortalEngine[]
}

/** What the cells call: open a setup, make it the default, ask to remove it. */
interface SetupTableMeta {
  open: (i: number) => void
  makeDefault: (i: number) => void
  remove: (i: number) => void
}
const tableMeta = (table: Table<SetupRow>) => table.options.meta as unknown as SetupTableMeta

// At module scope: columns rebuilt on every render would remount every cell.
const setupColumns: ColumnDef<SetupRow>[] = [
  {
    id: 'name', header: 'Name', meta: { minWidth: 200 },
    cell: ({ row: { original: r }, table }) => (
      <span className="flex min-w-0 items-center gap-2">
        {/* The name opens the setup from the keyboard; a click anywhere on the row does too. */}
        {/* eslint-disable-next-line no-restricted-syntax -- the keyboard way into a row that opens on click */}
        <button
          type="button"
          onClick={() => tableMeta(table).open(r.i)}
          aria-label={`Edit ${r.name}`}
          className="flex min-w-0 cursor-pointer rounded-sm text-left text-sm font-medium text-gray-900 focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none dark:text-gray-100"
        >
          {/* A name cut short shows in full on hover. */}
          <TruncatedText>{r.name}</TruncatedText>
        </button>
        {r.isDefault && <Chip size="small" color="blue">Default</Chip>}
        {r.check && <Chip size="small" color="red">Check</Chip>}
      </span>
    ),
  },
  {
    id: 'template', header: 'Template', size: 190,
    cell: ({ row: { original: r } }) => (
      <span className="block truncate text-sm text-gray-700 dark:text-gray-300">{(r.template ?? r.old)?.template_name ?? 'No template yet'}</span>
    ),
  },
  {
    id: 'kind', header: 'Translated by', size: 200,
    cell: ({ row: { original: r } }) => (
      <span className="flex items-center gap-2">
        {r.old ? (
          <Hint label={NOT_USABLE_REASON}><span className={cn('text-xs', chipTextClass('red'))} data-testid={`portal-org-setup-unusable-${r.i}`}>{NOT_USABLE}</span></Hint>
        ) : r.template?.kind && (
          // The engines' logos say who the AI is, once the setup is saved.
          <PortalKindChips kind={r.template.kind} automated={r.template.automated}
            ai={r.engines?.length ? <EngineLogos engines={r.engines} /> : undefined}
            data-testid={`portal-org-setup-kind-${r.i}`} />
        )}
      </span>
    ),
  },
  {
    id: 'languages', header: 'Languages', size: 160,
    cell: ({ row: { original: r } }) => (
      <span className="block truncate text-xs text-muted-foreground" data-testid={`portal-org-setup-languages-${r.i}`}>
        {r.template && <SetupLanguages setup={r.template} />}
      </span>
    ),
  },
  {
    id: 'actions', header: () => <span className="sr-only">Actions</span>, size: 76,
    cell: ({ row: { original: r }, table }) => (
      <div className="flex justify-end gap-1">
        {/* A filled radio marks the default; the others' radio makes them the default. */}
        {r.isDefault ? (
          <RowAction label="Default" disabled disabledReason="The default setup" onClick={() => {}}
            testId={`portal-org-setup-is-default-${r.i}`}>
            <CircleDot />
          </RowAction>
        ) : (
          <RowAction label="Make default" onClick={() => tableMeta(table).makeDefault(r.i)}
            testId={`portal-org-setup-make-default-${r.i}`}>
            <Circle />
          </RowAction>
        )}
        <RowDeleteAction label={`Remove ${r.name}`} tooltip="Remove" onClick={() => tableMeta(table).remove(r.i)}
          testId={`portal-org-setup-remove-${r.i}`} />
      </div>
    ),
  },
]

/** The target codes a setup's line shows before a +N chip. */
const MAX_TARGETS = 4

/** A template's languages as the portal offers them: an empty side is any language. */
function SetupLanguages({ setup }: { setup: PortalOrgSetup }) {
  const targets = setup.target_languages ?? []
  if (!setup.source_language && targets.length === 0) return <>Any language</>
  if (targets.length === 0) return <><LanguageCode code={setup.source_language ?? ''} /> → any language</>
  if (!setup.source_language) {
    const hidden = targets.length - MAX_TARGETS
    return (
      <>
        Any language → <LanguageCodes codes={targets.slice(0, MAX_TARGETS)} />
        {hidden > 0 && <OverflowChip count={hidden} tooltip={<LanguageCodes codes={targets} />} className="ml-1" />}
      </>
    )
  }
  return <LanguagePair source={setup.source_language} targets={targets} max={MAX_TARGETS} />
}

/** Language codes, one LanguageCode each, comma-separated. */
function LanguageCodes({ codes }: { codes: string[] }) {
  return codes.map((code, i) => (
    <Fragment key={code}><LanguageCode code={code} />{i < codes.length - 1 ? ', ' : ''}</Fragment>
  ))
}
