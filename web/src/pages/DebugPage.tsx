// DebugPage — the living component gallery (/debug).
//
// A hidden, always-on route (not linked in the nav) that renders every shared
// UI primitive and app composite in one place. Two jobs:
//   1. Surface drift — when the same concept is implemented three ways, you see
//      the three shapes next to each other here and can converge them.
//   2. Standardization workbench — tune a component once, in real theme tokens
//      (toggle light/dark via the header), and every page that uses it follows.
//
// Convention: when a bespoke bit of styling gets promoted to a named
// component, it lands in components/ui (or a feature folder) AND gets a
// section here. This page is the ratchet that keeps the
// named components in use instead of inline Tailwind creeping back.

import { useMemo, useState, type ReactNode } from 'react'
import { toast } from 'sonner'
import { Bell, ScrollText, Settings, ListFilter, LogOut, Building2, ChevronDown, Search, SlidersHorizontal, Check, LineChart, BarChart3, PieChart, Undo2, Workflow, Languages, TriangleAlert, FileText, FileSpreadsheet, Download, Plus, Pencil, RefreshCw, BookOpen, KeyRound, Mail, Upload, History, Rocket, Server } from 'lucide-react'
import { Alert } from '@/components/ui/alert'
import { Progress } from '@/components/ui/progress'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { AuthCard } from '@/components/auth/AuthCard'
import { AuthLoadCard } from '@/components/auth/AuthLoadCard'
import { OrDivider } from '@/components/auth/OrDivider'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { EditorSidebarSection } from '@/components/EditorSidebarSection'
import { Button } from '@/components/ui/button'
import { CreateButton } from '@/components/ui/create-button'
import { DeleteButton } from '@/components/ui/delete-button'
import { DuplicateButton } from '@/components/ui/duplicate-button'
import { RowAction, RowDeleteAction, RowDuplicateAction } from '@/components/list/RowAction'
import { SegmentRowAction, SegmentRowActionBar } from '../components/SegmentRowAction'
import { DownloadOptionsMenu, type DownloadOption } from '@/components/ui/download-options-menu'
import { OptionsMenu, type MenuOption } from '@/components/ui/options-menu'
import { ExpandButton } from '@/components/ui/expand-button'
import { SplitButton } from '@/components/ui/split-button'
import { PinButton } from '@/components/charts/PinButton'
import { CopyLinkButton } from '@/components/ui/copy-link-button'
import { AttachmentsField } from '@/components/issues/AttachmentsField'
import { addAttachments } from '@/components/issues/attachments'
import { IssueTextField } from '@/components/issues/IssueTextField'
import { MentionTextField } from '@/components/comments/MentionTextField'
import { FileDropOverlay } from '@/components/ui/file-drop-overlay'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { Combobox, MultiCombobox, createAction } from '@/components/ui/combobox'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/components/ui/tabs'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { RadioOption } from '@/components/ui/radio-option'
import { Hint, Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { RelativeTime } from '@/components/ui/relative-time'
import { TruncatedText } from '@/components/ui/truncated-text'
import { FitList } from '@/components/ui/fit-list'
import { Chip, ChipButton, chipStripeClass, chipSurfaceClass, type ChipColor } from '@/components/ui/chip'
import { AIStepChip, ExtensionTierChip, HumanStepChip, IntegrationBuiltInChip, HybridStepChip, MemberDisabledChip, MemberEmailChangedChip, PreinstalledChip, PretranslateStepChip, SourceReviewedChip, TermOtherDomainChip, TermPreferredChip, VendorOrgChip } from '@/components/ui/chip-presets'
import { SegmentStatusIcon, LockIcon } from '@/components/SegmentStatusIcon'
import { CountMeta } from '@/components/ui/count-meta'
import { DotSeparator } from '@/components/ui/dot-separator'
import { VerticalDivider } from '@/components/ui/vertical-divider'
import {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuLinkItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { DataTable, type ColumnDef, type DataTableGroupBy } from '@/components/ui/data-table'
import { Pagination } from '@/components/ui/pagination'
import { AddFilterMenu, AssetFilterBar, FilterChip, FilterOption, InlineRenameField, InlineNameField, AddItemButton, ClearFiltersButton, LoadMoreButton, NameCell, languageOptionRows, type MoreFilter } from '@/components/list'
import { FormField } from '@/components/ui/form-field'
import { InlineCreateForm } from '@/components/ui/inline-create-form'
import { CheckboxField } from '@/components/ui/checkbox-field'
import { Switch } from '@/components/ui/switch'
import { PapersConsent } from '@/components/store-terms/PapersConsent'
import { CheckboxList } from '@/components/ui/checkbox-list'
import { SearchOptionsFields } from '@/components/SearchOptions'
import { type SearchScope, type TextSearchOptions } from '@/lib/text-search'
import { EmptyState } from '@/components/layout/EmptyState'
import { CatalogueList, CatalogueRow } from '@/components/extensions/CatalogueRow'
import { PageHeader } from '@/components/layout/PageHeader'
import { Wordmark } from '@/components/layout/Wordmark'
import { PageContainer } from '@/components/layout/PageContainer'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import ConfirmDialog from '@/components/ConfirmDialog'
import { WorkflowStepsWithDeadlines } from '@/components/workflow/WorkflowDeadlines'
import { DeadlinePicker } from '@/components/ui/deadline-picker'
import { WorkflowStepsEditor, type WorkflowStep as WorkflowDeadlineStep } from '@/components/WorkflowStepsEditor'
import { DateTimePicker } from '@/components/ui/date-picker'
import { DateTimePickerDemo } from './debug/DatePickerDemos'
import { ChatBubbleDemo } from './debug/ChatBubbleDemos'
import { StepSliderDemo } from './debug/StepSliderDemo'
import { RangeSliderDemo } from './debug/RangeSliderDemo'
import { SortableGridRowDemo } from './debug/SortableGridRowDemo'
import { DefaultLabelFilterChipDemo, GroupedFilterChipDemo, LanguageFilterChipDemo, MultiAddFilterMenuDemo, PagedTableDemo } from './debug/ListDemos'
import { LanguageCode, LanguagePair } from '@/components/ui/language-code'
import { ReorderIcon } from '@/components/ui/reorder-icon'
import { DragHandle } from '@/components/ui/drag-handle'
import { Popover, PopoverContent, PopoverDescription, PopoverTitle, PopoverTrigger } from '@/components/ui/popover'
import { VirtualDataTable } from '@/components/ui/virtual-data-table'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { ColumnResizeHandle } from '@/components/ui/column-resize-handle'
import { PanelResizeHandle } from '@/components/ui/panel-resize-handle'
import { PanelLauncher } from '@/components/ui/panel-launcher'
import { cn } from '@/lib/utils'
import { usePanelResize } from '@/hooks/usePanelResize'
import { EditableTitle } from '@/components/list/EditableTitle'
import { CustomerLabel } from '@/components/customer/CustomerLabel'
import { SafeHTML } from '@/components/SafeHTML'
import ConflictBanner from '@/components/ConflictBanner'
import { TaskActions, TaskDeadlineChip, TaskNotes, TaskStepChip } from '@/components/TaskControls'
import { TaskNoteChips } from '@/components/TaskNoteChips'
import type { JobStepAssignment } from '@/api'
import type { TaskMode, TooltipJob } from '@/lib/current-task'
import type { PipelineBadgeInfo } from '@/lib/project-logic'
import { SessionBanner, SessionBannerAction } from '@/components/layout/SessionBanner'
import { SlimCollapsibleSection } from '@/components/layout/SlimCollapsibleSection'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { SubNav } from '@/components/layout/SubNav'
import { SelectionBar, SelectionBarDivider } from '@/components/list/SelectionBar'
import { SelectAllCheckbox } from '@/components/list/SelectAllCheckbox'
import { RowSelectCheckbox } from '@/components/list/RowSelectCheckbox'
import { listRowClass, listCardClass } from '@/components/list/list-row'
import { EditPanel } from '@/components/ui/edit-panel'
import { SectionInfo } from '@/components/ui/section-info'
import { ProviderModelChip } from '@/components/ai/ProviderModelChip'
import { ProviderTile, ProviderTileRow } from '@/components/ai/ProviderTile'
import { LinkTile, LinkTileIcon } from '@/components/ui/link-tile'
import { useForm, useWatch } from 'react-hook-form'
import { usePageTitle } from '../hooks/usePageTitle'
import { TextLink } from '@/components/ui/text-link'
import { DescriptionList, DescriptionItem } from '@/components/ui/description-list'
import { OpenLinkButton } from '@/components/ui/open-link-button'
import { LinkedText } from '@/components/ui/linked-text'
import { SaveStatus } from '@/components/ui/save-status'
import { CodeBlock } from '@/components/ui/code-block'
import { useSavedFlash } from '@/hooks/useSavedFlash'
import { WorkflowStepChips } from '@/components/workflow/WorkflowStepChips'
import { StepScopeFields } from '@/components/workflow/StepScopeFields'
import { StepScopeChip } from '@/components/workflow/StepScopeChip'
import { defaultStepScope, type StepScope } from '@/lib/step-scope'
import { MTRouterLink } from '@/components/workflow/RawMTPane'
import { SpecChart } from '@/components/charts/SpecChart'
import type { ChartSpec } from '@/api'
import { nameRegexError } from '@/lib/name-filter'

const GALLERY_PIE: ChartSpec = {
  type: 'pie', x_key: 'target_language', series: ['words'],
  data: [{ target_language: 'de', words: 274_000 }, { target_language: 'fr', words: 131_000 }, { target_language: 'es', words: 52_000 }, { target_language: '', words: 4_000 }],
}

const GALLERY_BARS: ChartSpec = {
  type: 'bar', x_key: 'week', series: ['words'], series_key: 'origin',
  data: ['2026-09-21', '2026-09-28', '2026-10-05', '2026-10-12'].flatMap((week, i) => [
    { week, origin: 'mt', words: 30_000 + i * 8_000 },
    { week, origin: 'tm', words: 12_000 + i * 2_000 },
    { week, origin: 'file_import', words: 4_000 },
  ]),
}

// --- Local gallery scaffolding (only used on this page) ---

const DEBUG_DOWNLOAD_OPTIONS: DownloadOption<'csv' | 'xlsx'>[] = [
  { id: 'xlsx', label: 'Excel (XLSX)', hint: 'One block per language', icon: FileSpreadsheet },
  { id: 'csv', label: 'CSV', hint: 'Plain table, for import', icon: FileText, disabled: true },
]

const DEBUG_DOWNLOAD_OPTIONS_NO_HINTS = DEBUG_DOWNLOAD_OPTIONS.map(({ hint: _hint, ...o }) => o)
const DEBUG_MENU_OPTIONS: MenuOption<'file' | 'history'>[] = [
  { id: 'file', label: 'Import a file…', hint: 'TMX, XLIFF, Excel or CSV', icon: Upload },
  { id: 'history', label: 'Import history', hint: 'Last: glossary-export.tmx, 120 of 150 units imported', icon: History, separated: true },
]

function Section({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <section className="border-b border-gray-200 dark:border-gray-800 py-8 last:border-b-0">
      <h2 className="text-lg font-semibold text-gray-900 dark:text-gray-100">{title}</h2>
      {description && <p className="mt-1 text-sm text-gray-500 dark:text-gray-400 max-w-2xl">{description}</p>}
      <div className="mt-4 space-y-6">{children}</div>
    </section>
  )
}

// A labeled group nested inside a Section — for a customized variant of a
// component (DeleteButton under Button) or a facet of one (the chip
// sub-sections: samples, pre-defined, composed).
function SubSection({ title, description, children }: { title: string; description?: string; children: ReactNode }) {
  return (
    <div className="border-l-2 border-gray-200 pl-4 dark:border-gray-800">
      <h3 className="text-sm font-semibold text-gray-700 dark:text-gray-300">{title}</h3>
      {description && <p className="mt-0.5 text-sm text-gray-500 dark:text-gray-400 max-w-2xl">{description}</p>}
      <div className="mt-3 space-y-6">{children}</div>
    </div>
  )
}

/** SaveStatus through a pretend save: one second of Saving..., then Saved ✓. */
function SaveStatusDemo() {
  const [saving, setSaving] = useState(false)
  const [saved, flashSaved] = useSavedFlash()
  const save = () => {
    setSaving(true)
    setTimeout(() => { setSaving(false); flashSaved() }, 1000)
  }
  return (
    <span className="flex items-center gap-3">
      <Button variant="outline" size="sm" onClick={save} disabled={saving}>Change a field</Button>
      <SaveStatus saving={saving} saved={saved} />
    </span>
  )
}

function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
      <div className="w-40 shrink-0 text-xs font-mono uppercase tracking-wide text-gray-400 dark:text-gray-500">
        {label}
      </div>
      {/* Fills the row, so a `w-full` demo is as wide as the page allows. */}
      <div className="flex min-w-0 flex-wrap items-center gap-3 sm:flex-1">{children}</div>
    </div>
  )
}

const BUTTON_VARIANTS = ['default', 'contrast', 'outline', 'ghost', 'destructive', 'success', 'final', 'deliver', 'success-outline', 'warning-outline'] as const
const BUTTON_SIZES = ['xs', 'sm', 'default'] as const
const CHIP_COLORS: ChipColor[] = ['grey', 'blue', 'yellow', 'green', 'red']

// InlineRenameField is the always-editing input used for rename-in-place in list
// rows. The gallery keeps its own value so you can type in it.
// WorkflowStepChips with `selection`: the Reject dialog's step picker.
function SelectableStepsDemo() {
  const [value, setValue] = useState<number | null>(1)
  return (
    <WorkflowStepChips
      steps={[
        { name: 'Translation', step_type: 'human', step_definition_id: 2 },
        { name: 'Check', step_type: 'hybrid', step_definition_id: 3, ai_router_id: 1, ai_router_name: 'Default QE+APE router' },
        { name: 'Review', step_type: 'human', step_definition_id: 4 },
      ]}
      selection={{
        value,
        onChange: setValue,
        blockReason: i => (i === 2 ? 'The current step' : undefined),
        'aria-label': 'Step',
      }}
      trailing={i => <Chip color={i === 2 ? 'yellow' : 'green'} className="ml-auto">{i === 2 ? 'In progress' : 'Completed'}</Chip>}
    />
  )
}

// StepScopeFields as the step library dialog uses it: a hybrid step with the
// AI default, so the In scope column shows; the chip reads the same value.
function StepScopeFieldsDemo({ stepType }: { stepType: 'hybrid' | 'human' }) {
  const [value, setValue] = useState<StepScope>(() => ({
    ...defaultStepScope(stepType),
    approve_types: ['ice'],
  }))
  return (
    <div className="w-full max-w-lg space-y-2">
      <StepScopeChip scope={value} stepType={stepType} />
      <StepScopeFields value={value} onChange={setValue} stepType={stepType} />
    </div>
  )
}

// The name shows its error once left empty, as `mode: 'onTouched'` does.
function InlineCreateFormDemo() {
  const [open, setOpen] = useState(true)
  const [name, setName] = useState('')
  const [touched, setTouched] = useState(false)
  if (!open) return <Button variant="outline" size="sm" onClick={() => setOpen(true)}>Open the form again</Button>
  return (
    <div className="w-full max-w-2xl">
      <InlineCreateForm onSubmit={e => e.preventDefault()} onCancel={() => { setName(''); setTouched(false); setOpen(false) }} submitting={false} valid={name.trim() !== ''}>
        <FormField label="Name" required error={touched && !name.trim() ? 'Name is required' : undefined} className="flex-1">
          <Input value={name} onChange={e => setName(e.target.value)} onBlur={() => setTouched(true)} placeholder="e.g. Strict QA" />
        </FormField>
        <FormField label="Description" className="flex-1">
          <Input placeholder="Optional description" />
        </FormField>
      </InlineCreateForm>
    </div>
  )
}

function InlineRenameDemo() {
  const [value, setValue] = useState('Rename me')
  return (
    <InlineRenameField value={value} onChange={setValue} onSubmit={() => {}} onCancel={() => {}} />
  )
}

// Engine demos. The list carries chips and one pinned action so the full
// anatomy is visible in one open: search, action + divider, selection pinned
// above a divider, then the rest. The AI engine's `triggerChip` keeps the
// closed field short while its row says more.
const DEMO_ENGINES = [
  { value: 'deepl', label: 'DeepL', chip: 'MT' },
  { value: 'google', label: 'Google Translate', chip: 'MT' },
  { value: 'gpt', label: 'Default AI MT engine', chip: 'gpt-4o · OpenAI', triggerChip: 'gpt-4o' },
  { value: 'mock', label: 'Mock', chip: 'test' },
]

function EngineComboboxDemo({ clearable, searchable }: { clearable?: boolean; searchable?: boolean }) {
  const [value, setValue] = useState('google')
  return <Combobox value={value} onChange={setValue} options={DEMO_ENGINES} clearable={clearable} searchable={searchable} placeholder="None" className="w-64" />
}

// description — a small grey line under each label, for rows that need a few
// words each. The closed field keeps the label and the chip.
const DEMO_PEOPLE = [
  { value: 'lina', label: 'Lina Linguist', chip: 'Linguist', description: 'en→de match · no active jobs' },
  { value: 'vera', label: 'Vera Admin', chip: 'Admin', description: 'no language pairs set · 2 active jobs' },
  { value: 'wanda', label: 'Wanda Waiting', chip: 'Linguist', description: 'no en→de language pair', disabled: true },
]

function PeopleComboboxDemo() {
  const [value, setValue] = useState('')
  return <Combobox value={value} onChange={setValue} options={DEMO_PEOPLE} placeholder="Choose a person…" className="w-80" />
}

// triggerDisplay="chip" — the field shows the pick's chip and drops its label,
// for a list whose chip is the answer. The rows keep both.
function EngineChipTriggerDemo() {
  const [value, setValue] = useState('gpt')
  return (
    <Combobox value={value} onChange={setValue} options={DEMO_ENGINES} triggerDisplay="chip" className="w-64" />
  )
}

function EngineActionsDemo() {
  const [value, setValue] = useState('')
  return (
    <Combobox
      value={value}
      onChange={setValue}
      options={DEMO_ENGINES}
      // A plain pinned action, and createAction — the "+ Create new…" flow that
      // resolves to an id and selects it (null here, so nothing moves).
      actions={[
        { key: 'new-engine', label: 'New MT engine', onSelect: () => {} },
        createAction('Create new engine…', async () => null, () => {}),
        { key: 'azure', label: 'Microsoft Azure', hint: 'Add a key', onSelect: () => {} },
      ]}
      placeholder="Select engine"
      className="w-64"
    />
  )
}

// Seeded past the field width so the "+N" overflow badge is visible; toggle
// rows in the dropdown to watch chips and the badge trade places.
// `wrap`: chips flow onto further lines and the field grows, instead of the
// default fixed row that collapses the overflow into "+N".
function EngineMultiDemo({ wrap = false }: { wrap?: boolean }) {
  const [value, setValue] = useState<string[]>(['deepl', 'google', 'libre'])
  return (
    <MultiCombobox
      value={value}
      onChange={setValue}
      options={DEMO_ENGINES}
      placeholder="Add engines"
      className="w-72"
      wrap={wrap}
    />
  )
}


// `anyLabel`: an "Any …" option that stands alone. Empty is Any; picking Any
// clears the picks, picking an engine clears Any.
function AnyMultiDemo() {
  const [value, setValue] = useState<string[]>([])
  return <MultiCombobox value={value} onChange={setValue} options={DEMO_ENGINES} anyLabel="Any engine" className="w-72" />
}

// Dialog is used controlled across the app (open + onOpenChange), opened from an
// external button — mirrored here.
function DialogDemo() {
  const [open, setOpen] = useState<'fixed' | 'draggable' | 'full' | null>(null)
  const draggable = open === 'draggable'
  return (
    <>
      <Button variant="outline" onClick={() => setOpen('fixed')}>Open dialog</Button>
      <Button variant="outline" onClick={() => setOpen('draggable')}>Open draggable dialog</Button>
      <ExpandButton onClick={() => setOpen('full')} />
      <Dialog open={open === 'full'} onOpenChange={v => !v && setOpen(null)}>
        <DialogContent size="full">
          <DialogHeader>
            <DialogTitle>Full-window dialog</DialogTitle>
            <DialogDescription>size=&quot;full&quot;: the window but a 1rem margin, a flex column whose body scrolls inside.</DialogDescription>
          </DialogHeader>
          <div className="min-h-0 flex-1 overflow-auto rounded-md border border-gray-200 dark:border-gray-800" />
        </DialogContent>
      </Dialog>
      <Dialog open={open === 'fixed' || open === 'draggable'} onOpenChange={v => !v && setOpen(null)}>
        <DialogContent draggable={draggable} className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>Create translation memory</DialogTitle>
            <DialogDescription>
              {draggable ? 'Drag the header to move this dialog.' : 'Give it a name — you can add entries later.'}
            </DialogDescription>
          </DialogHeader>
          <div className="py-2">
            <FormField label="Name" required>
              <Input placeholder="e.g. Marketing TM" />
            </FormField>
          </div>
          <DialogFooter className="mt-4">
            <Button variant="outline" onClick={() => setOpen(null)}>Cancel</Button>
            <Button onClick={() => setOpen(null)}>Create</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}

// DataTable demo — a tiny static terminology-shaped dataset.
type DemoTerm = { term: string; translation: string; status: string }
const DEMO_TABLE_COLUMNS: ColumnDef<DemoTerm>[] = [
  { accessorKey: 'term', header: 'Term' },
  { accessorKey: 'translation', header: 'Translation' },
  {
    accessorKey: 'status',
    header: 'Status',
    cell: ({ row }) => (
      <Chip color={row.original.status === 'Approved' ? 'green' : 'yellow'}>
        {row.original.status}
      </Chip>
    ),
  },
]
const DEMO_TABLE_ROWS: DemoTerm[] = [
  { term: 'invoice', translation: 'factura', status: 'Approved' },
  { term: 'shipping', translation: 'envío', status: 'Pending' },
  { term: 'warranty', translation: 'garantía', status: 'Approved' },
]

// Group rows: one full-width row before the rows that share a key.
const DEMO_TABLE_GROUP_BY: DataTableGroupBy<DemoTerm> = {
  key: term => term.status,
  header: (status, terms) => <span className="font-medium">{status} <span className="text-xs font-normal text-muted-foreground">{terms.length}</span></span>,
}
const DEMO_TABLE_GROUPED_ROWS = [...DEMO_TABLE_ROWS].sort((a, b) => a.status.localeCompare(b.status))
// Groups that open and close: the name is a DisclosureToggle, a closed group
// sits on the rows' background, and the rows indent to the group's name.
const DEMO_TABLE_INDENTED_COLUMNS: ColumnDef<DemoTerm>[] = DEMO_TABLE_COLUMNS.map((column, i) =>
  i === 0 ? { ...column, meta: { className: 'pl-8.5' } } : column)
function DataTableOpenCloseGroupsDemo() {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set(['Approved']))
  const groupBy = useMemo<DataTableGroupBy<DemoTerm>>(() => {
    const toggle = (status: string) => setOpen(prev => {
      const next = new Set(prev)
      if (!next.delete(status)) next.add(status)
      return next
    })
    return {
      key: term => term.status,
      closed: status => !open.has(status),
      onToggle: toggle,
      header: (status, terms) => (
        <div className="flex items-center gap-2">
          <DisclosureToggle open={open.has(status)} onToggle={() => toggle(status)} variant="row" className="font-medium">{status}</DisclosureToggle>
          <span className="ml-auto text-xs text-muted-foreground">{terms.length}</span>
        </div>
      ),
    }
  }, [open])
  return <DataTable columns={DEMO_TABLE_INDENTED_COLUMNS} data={DEMO_TABLE_GROUPED_ROWS} groupBy={groupBy} />
}

// The sort header states: an unsorted column, then two levels with rank badges.
const noop = () => {}
const DEMO_SORTED_COLUMNS: ColumnDef<DemoTerm>[] = [
  { ...DEMO_TABLE_COLUMNS[0], meta: { sort: { direction: null, onToggle: noop } } },
  { ...DEMO_TABLE_COLUMNS[1], meta: { sort: { direction: 'desc', rank: 2, onToggle: noop } } },
  { ...DEMO_TABLE_COLUMNS[2], meta: { sort: { direction: 'asc', rank: 1, hint: 'Shift+click to sort by more than one column.', onToggle: noop } } },
]

// Option groups: orgs, a line, then people.
const DEMO_GROUPED = [
  { value: 'org:1', label: 'Acme', group: 'orgs' },
  { value: 'org:2', label: 'Globex', group: 'orgs' },
  { value: 'user:7', label: 'Rita', chip: 'Acme', group: 'people' },
  { value: 'user:8', label: 'Carl', chip: 'Globex', group: 'people' },
]
function GroupedMultiDemo() {
  const [value, setValue] = useState<string[]>([])
  return <MultiCombobox value={value} onChange={setValue} options={DEMO_GROUPED} placeholder="Any reporter" className="w-64" />
}

// VirtualDataTable needs a scroll viewport + enough rows to actually virtualize.
const DEMO_VIRTUAL_ROWS: DemoTerm[] = Array.from({ length: 60 }, (_, i) => ({
  term: `term ${i + 1}`,
  translation: `término ${i + 1}`,
  status: i % 3 === 0 ? 'Approved' : 'Pending',
}))

// DeadlinePicker — holds its own value so the gallery's chip actually changes.
function DeadlinePickerDemo({ initial = null, variant }: { initial?: string | null; variant?: 'chip' | 'field' }) {
  const [value, setValue] = useState<string | null>(initial)
  return <DeadlinePicker value={value} onChange={setValue} variant={variant} aria-label="Demo deadline" />
}

function WorkflowStepsWithDeadlinesReadOnlyDemo() {
  const steps: WorkflowDeadlineStep[] = [
    { step_definition_id: 1, name: 'Translation', step_type: 'human', deadline: '2030-03-04T16:00:00Z', language_deadlines: { de: '2030-03-02T16:00:00Z' } },
    { step_definition_id: 2, name: 'Review', step_type: 'human', deadline: null },
  ]
  return <WorkflowStepsWithDeadlines steps={steps} targetLanguages={['de', 'fr', 'es']} />
}

function WorkflowStepsPerLanguageDemo({ targetLanguages = ['de', 'fr', 'es'] }: { targetLanguages?: string[] }) {
  const steps: WorkflowDeadlineStep[] = [
    { step_definition_id: 1, name: 'Translation', step_type: 'human', deadline: '2030-03-04T16:00:00Z', language_deadlines: { de: '2030-03-02T16:00:00Z' } },
    { step_definition_id: 3, name: 'Legal review', step_type: 'human', deadline: '2030-03-06T16:00:00Z', language_scope: 'only', scope_languages: ['de'] },
    { step_definition_id: 2, name: 'Review', step_type: 'human', deadline: null, language_scope: 'except', scope_languages: ['es'] },
  ]
  return <WorkflowStepsWithDeadlines steps={steps} targetLanguages={targetLanguages} />
}

function WorkflowStepsWithDeadlinesDemo() {
  const [steps, setSteps] = useState<WorkflowDeadlineStep[]>([
    {
      step_definition_id: 1, name: 'Translation', step_type: 'human',
      deadline: '2026-07-15T17:00:00Z', language_deadlines: { de: '2026-07-14T09:00:00Z' },
    },
    { step_definition_id: 2, name: 'Review', step_type: 'human', deadline: null },
  ])
  return <WorkflowStepsWithDeadlines steps={steps} targetLanguages={['de', 'fr', 'es']} onChange={setSteps} />
}

// WorkflowStepsEditor on a project: step 1 is locked, steps 2–3 sort.
function WorkflowStepsEditorDemo() {
  const [steps, setSteps] = useState<WorkflowDeadlineStep[]>([
    { id: 1, step_definition_id: 1, name: 'Translation', step_type: 'human', deadline: null, locked: true, reached_jobs: 3 },
    { id: 2, step_definition_id: 2, name: 'Review', step_type: 'human', deadline: null, language_scope: 'only', scope_languages: ['de'] },
    { id: 3, step_definition_id: 3, name: 'Proofread', step_type: 'human', deadline: null },
  ])
  return <WorkflowStepsEditor steps={steps} onChange={setSteps} sourceLang="en" targetLangs={['de', 'fr']} deadlines />
}

// EditableTitle — name + pencil that swaps to an inline rename field. Keeps its
// own value so the rename round-trips in the gallery.
function EditableTitleDemo() {
  const [name, setName] = useState('Acme localization')
  return <EditableTitle name={name} onRename={setName} className="text-xl font-semibold text-gray-900 dark:text-gray-100" />
}

// ConflictBanner — the optimistic-lock (409) side-by-side banner. Static text
// props; the pick-a-side buttons no-op here.
function ConflictBannerDemo() {
  return (
    <ConflictBanner
      editedByUserId={2}
      editedByName="Dana Reviewer"
      currentUserId={1}
      theirText="La factura vence en 30 días."
      myEditText="La factura vence en treinta días."
      onUseTheirs={() => {}}
      onUseMine={() => {}}
    />
  )
}

// TaskControls — one row per mode of the CAT editor's current task: the
// breadcrumb's step and deadline chips, its actions, and the notes row. Buttons no-op.
const DEMO_TASK_STEP: JobStepAssignment = {
  id: 1, job_id: 1, workflow_step_id: 1, assigned_to: null, status: 'in_progress', started_at: null,
  completed_at: null, created_at: '2026-09-01T00:00:00Z', step_name: 'Review', step_order: 1,
  role_required: 'linguist', step_type: 'human', ai_router_id: null, assignee_name: null, assignee_email: null,
  rejection_reason: '', handoff_note: null, deadline: '2030-01-15T12:00:00Z',
}
const DEMO_SENT_BACK_STEP: JobStepAssignment = {
  ...DEMO_TASK_STEP, id: 2, workflow_step_id: 2, step_name: 'Proofread', step_order: 2,
  status: 'rejected', rejection_reason: 'Two dates are still in US format.',
}
const DEMO_TASK_MODES: [TaskMode, string][] = [
  ['editable', 'in_progress'], ['reopenable', 'completed'], ['read_only', 'completed'],
  ['errored', 'in_progress'], ['automation_running', 'in_progress'], ['archived', 'in_progress'], ['none', 'pending'],
]
const DEMO_RETRYING_PIPELINE: PipelineBadgeInfo = {
  label: 'Retrying AI step after an error', color: 'yellow', pulse: true,
  retryReason: 'The AI step could not complete: OpenAI is limiting requests. Wait a minute and try again.',
}
const DEMO_TASK_JOB: TooltipJob = {
  counts: { total: 0, untranslated: 0, pre_translated: 0, auto_approved: 0, needs_review: 0, approved: 0, clearable_non_confirmed: 0, clearable_all: 0 },
  failed_phase: 'ai_step',
}
const DEMO_AI_LAST_RUN = { sent: 17, skipped: [
  { reason: 'approved' as const, type: 'file_import', count: 88 },
  { reason: 'empty' as const, type: 'untranslated', count: 23 },
] }
function TaskControlsDemo() {
  return DEMO_TASK_MODES.map(([mode, status]) => {
    const step = {
      ...DEMO_TASK_STEP, status,
      handoff_note: mode === 'editable' ? 'Please check the terminology in section 3.' : null,
      ai_last_run: mode === 'editable' ? DEMO_AI_LAST_RUN : null,
    }
    // The editable row carries the chips (hand-off comment, last AI run) and a sent-back step.
    const steps = mode === 'editable' ? [step, DEMO_SENT_BACK_STEP] : [step]
    const task = { mode, step: mode === 'none' ? null : step }
    return (
      <Row key={mode} label={mode}>
        <div className="w-[44rem] space-y-2">
          <div className="flex items-center justify-between gap-3">
            <div className="flex items-center gap-1.5">
              <TaskStepChip task={task} steps={steps} job={DEMO_TASK_JOB} isFinalStep={false} />
              <TaskDeadlineChip task={task} myParts={{ limited: false, mine: [] }} />
            </div>
            <div className="flex items-center gap-2">
            <TaskNoteChips task={task} steps={steps} />
            <TaskActions
              task={task}
              isFinalStep={false}
              canRerun
              canReject
              onRerun={() => {}}
              onComplete={() => {}}
              onReject={() => {}}
            />
            </div>
          </div>
          <TaskNotes
            task={task}
            steps={steps}
            errorMessage="The AI engine returned an error (HTTP 503). Try again later."
            pipeline={mode === 'automation_running' ? DEMO_RETRYING_PIPELINE : null}
            onSkipAIStep={() => {}}
          />
        </div>
      </Row>
    )
  })
}

// InlineNameField is react-hook-form-bound (register + watched value); the
// gallery spins up a tiny local form so it round-trips without a real submit.
function InlineNameFieldDemo() {
  const { register, control } = useForm({ defaultValues: { name: 'Production reviewer' } })
  const name = useWatch({ control, name: 'name' })
  return <InlineNameField value={name} register={register('name')} />
}

// EditPanel — the shared edit/new shell. Also RHF-bound; Save/Delete/Cancel no-op.
function EditPanelDemo() {
  const { register, control, handleSubmit } = useForm({ defaultValues: { name: 'GPT-4o default' } })
  const name = useWatch({ control, name: 'name' })
  return (
    <EditPanel
      testId="debug-edit-panel"
      name={name}
      register={register('name')}
      namePlaceholder="e.g. Production reviewer"
      onSubmit={handleSubmit(() => {})}
      onCancel={() => {}}
      onDelete={() => {}}
      saveLabel="Save"
    >
      <FormField label="Model">
        <Input placeholder="gpt-4o" />
      </FormField>
    </EditPanel>
  )
}

// SearchOptions — the TM browser's search options row (inline, with Exact).
function SearchOptionsDemo() {
  const [tm, setTm] = useState<TextSearchOptions>({ searchSource: true, searchTarget: true, exactMatch: false, wholeWord: false, caseSensitive: false, useRegex: false })
  return (
    <div className="space-y-3">
      <Row label="TM browser">
        <SearchOptionsFields options={tm} onChange={p => setTm(o => ({ ...o, ...p }))} withExactMatch regexHelp="tm" testIdPrefix="gallery-tm-search" />
      </Row>
      <Row label="with error">
        <SearchOptionsFields options={{ ...tm, useRegex: true }} onChange={() => {}} withExactMatch regexError="Invalid regular expression" regexHelp="tm" testIdPrefix="gallery-tm-search-error" />
      </Row>
    </div>
  )
}

// PapersConsent — the one tick on the papers an organization accepts.
function PapersConsentDemo() {
  const [checked, setChecked] = useState(false)
  return (
    <div className="max-w-md">
      <PapersConsent checked={checked} onChange={setChecked} papers={[
        { id: 'store-terms', name: 'OpenLoc Integration Store Terms', url: 'https://store.openloc.com/terms', version: '', accept: true },
      ]} />
    </div>
  )
}

function SwitchDemo() {
  const [on, setOn] = useState(true)
  return (
    <Row label="On · disabled · loading">
      <Switch checked={on} onCheckedChange={setOn} aria-label="Demo switch" />
      <Switch checked={false} onCheckedChange={() => {}} disabled aria-label="Disabled switch" />
      <Switch checked onCheckedChange={() => {}} loading aria-label="Saving switch" />
      <Switch checked={false} onCheckedChange={() => {}} loading aria-label="Saving switch, off" />
    </Row>
  )
}

// CheckboxField — labeled checkbox rows; the gallery holds their checked state.
function CheckboxFieldDemo() {
  const [prefs, setPrefs] = useState({ a: true, b: false, c: true })
  const set = (k: 'a' | 'b' | 'c') => (v: boolean) => setPrefs(p => ({ ...p, [k]: v }))
  return (
    <div className="max-w-md space-y-3">
      <CheckboxField checked={prefs.a} onChange={set('a')} label="Task assignment" description="When you are assigned to a workflow step" />
      <CheckboxField checked={prefs.b} onChange={set('b')} label="Deadline approaching" description="When a job deadline is within 24 hours" />
      <CheckboxField checked={prefs.c} onChange={set('c')} label="Label only (no description)" />
      <CheckboxField checked disabled onChange={() => {}} label="Disabled" description="Not interactive" />
      <CheckboxField size="legal" checked={prefs.c} onChange={set('c')} label={<>I accept the <TextLink href="https://example.com" newTab newTabIcon={false} wrap>Store Terms</TextLink> and the <TextLink href="https://example.com" newTab newTabIcon={false} wrap>Hosted Data Processing Agreement</TextLink> for this organization.</>} />
      <div className="flex items-center gap-3 pt-2">
        <CheckboxField size="compact" checked={prefs.a} onChange={set('a')} label="Aa" />
        <CheckboxField size="compact" checked={prefs.b} onChange={set('b')} label="Include locked" />
        <span className="text-xs text-muted-foreground">size="compact" — flags beside a search or find field</span>
      </div>
    </div>
  )
}

// CheckboxList — the gallery holds the selection.
function CheckboxListDemo() {
  const langs = ['de', 'fr', 'ja']
  const [picked, setPicked] = useState<Set<string>>(() => new Set(langs))
  return (
    <div className="max-w-xs">
      <CheckboxList
        label="Target languages"
        items={langs.map(l => ({ key: l, label: <LanguageCode code={l} /> }))}
        selected={picked}
        onChange={setPicked}
      />
    </div>
  )
}

// ConfirmDialog is controlled — the gallery opens it from a trigger button.
function ConfirmDialogDemo({ withSecondary = false }: { withSecondary?: boolean }) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button variant="destructive" onClick={() => setOpen(true)}>
        {withSecondary ? 'Open confirm dialog with two choices' : 'Open confirm dialog'}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={withSecondary ? 'Overwrite and unlock segments?' : 'Delete this thing?'}
        description={withSecondary
          ? 'This is a demo — nothing happens. The second action is the safer way to go ahead.'
          : 'This is a demo — nothing happens. Confirms are destructive by default.'}
        details={withSecondary ? undefined : <ul className="list-disc pl-5"><li>Optional details</li><li>under the description</li></ul>}
        actionLabel={withSecondary ? 'Overwrite and unlock' : undefined}
        secondaryAction={withSecondary ? { label: 'Overwrite, keep locked', onConfirm: () => setOpen(false) } : undefined}
        onConfirm={() => setOpen(false)}
      />
    </>
  )
}

/** Sections the page opens together: open + onOpenChange, driven by Expand all. */
function ControlledSectionsDemo() {
  const [open, setOpen] = useState<Record<string, boolean>>({})
  const names = ['HTML', 'Excel']
  const allOpen = names.every(n => open[n])
  return (
    <div className="w-full">
      <div className="mb-2 flex justify-end">
        <TextLink onClick={() => setOpen(Object.fromEntries(names.map(n => [n, !allOpen])))}>
          {allOpen ? 'Collapse all' : 'Expand all'}
        </TextLink>
      </div>
      <div>
        {names.map(n => (
          <SlimCollapsibleSection key={n} title={n} size="compact" toggleLabel="2 profiles" variant="grouped"
            open={!!open[n]} onOpenChange={o => setOpen(prev => ({ ...prev, [n]: o }))}>
            <div className={listRowClass}><span className="font-medium">{n} profiles</span></div>
          </SlimCollapsibleSection>
        ))}
      </div>
    </div>
  )
}

function DisclosureToggleDemo() {
  const [open, setOpen] = useState<Record<string, boolean>>({ row: true })
  const toggle = (k: string) => setOpen(o => ({ ...o, [k]: !o[k] }))
  return (
    <div className="space-y-3">
      {(['default', 'caps', 'field', 'row'] as const).map(v => (
        <Row key={v} label={v}>
          <DisclosureToggle variant={v} open={!!open[v]} onToggle={() => toggle(v)}>
            {v === 'row' ? 'June release analysis' : 'Show details'}
          </DisclosureToggle>
        </Row>
      ))}
      <Row label="row, trailing">
        <DisclosureToggle variant="row" chevron="trailing" open={!!open.trailing} onToggle={() => toggle('trailing')} className="max-w-sm">
          Set up AI
        </DisclosureToggle>
      </Row>
    </div>
  )
}

// AssetFilterBar on local state: the search box with its Regex option, alone
// or with the "Created by" chip, a filter behind the icon and "Clear filters".
function AssetFilterBarDemo({ withCreator }: { withCreator?: boolean }) {
  const [search, setSearch] = useState('')
  const [regex, setRegex] = useState(false)
  const [createdBy, setCreatedBy] = useState<number | null>(null)
  const [target, setTarget] = useState<string | null>(null)
  const suffix = withCreator ? 'creator' : 'search'
  const targets = [{ code: 'de', name: 'German' }, { code: 'fr', name: 'French' }]
  const more: MoreFilter[] = [{
    key: 'target',
    label: 'Target',
    value: target?.toUpperCase() ?? null,
    onRemove: () => setTarget(null),
    options: close => languageOptionRows(targets, target, code => { setTarget(code); close() }),
  }]
  return (
    <AssetFilterBar
      total={3}
      search={search}
      onSearchChange={setSearch}
      placeholder={withCreator ? 'Search translation memories...' : 'Search TM profiles...'}
      searchTestId={`debug-asset-filter-${suffix}`}
      regex={{ value: regex, onChange: setRegex, testId: `debug-asset-filter-${suffix}-regex`, error: nameRegexError(search, regex) }}
      createdBy={withCreator ? {
        value: createdBy,
        onChange: setCreatedBy,
        myUserId: 1,
        options: [{ id: 1, name: 'Ana Ruiz' }, { id: 2, name: 'Ben Okafor' }],
        testId: 'debug-asset-filter-created-by',
      } : undefined}
      more={withCreator ? { filters: more, testIdPrefix: 'debug-asset-filter' } : undefined}
      onClear={withCreator ? () => { setRegex(false); setCreatedBy(null); setTarget(null) } : undefined}
      clearTestId="debug-asset-filter-clear"
    />
  )
}

// Self-contained FilterChip demo — the chip is controlled (it closes on select),
// so the gallery wires a tiny local state to show the selected value.
function FilterChipDemo({ size, removable }: { size?: 'sm' | 'md'; removable?: boolean }) {
  const [value, setValue] = useState<string | null>(null)
  const [shown, setShown] = useState(true)
  const options = ['Draft', 'In progress', 'Completed']
  if (!shown) return <Button variant="outline" size="xs" onClick={() => setShown(true)}>Show the chip again</Button>
  return (
    <FilterChip
      size={size}
      onRemove={removable ? () => { setShown(false); setValue(null) } : undefined}
      label="Status"
      value={value}
      testId={`debug-filter-chip-${size ?? 'sm'}${removable ? '-removable' : ''}`}
      searchable={false}
      render={(close) => (
        <>
          <FilterOption selected={value == null} onClick={() => { setValue(null); close() }}>
            All
          </FilterOption>
          {options.map((o) => (
            <FilterOption key={o} selected={value === o} onClick={() => { setValue(o); close() }}>
              {o}
            </FilterOption>
          ))}
        </>
      )}
    />
  )
}

// A chip holding several values: its options are `multi` toggles that leave
// the popover open (the project list's Deadline filter).
function MultiFilterChipDemo() {
  const [values, setValues] = useState<string[]>([])
  const options = ['Overdue', 'Due within 24h', 'Due in 1–7 days']
  const toggle = (o: string) => setValues(options.filter(x => (x === o) !== values.includes(x)))
  return (
    <FilterChip
      size="sm"
      label="Deadline"
      value={values.length ? values.join(', ') : null}
      testId="debug-filter-chip-multi"
      searchable={false}
      render={(close) => (
        <>
          <FilterOption selected={!values.length} onClick={() => { setValues([]); close() }}>All</FilterOption>
          {options.map((o) => (
            <FilterOption key={o} multi selected={values.includes(o)} onClick={() => toggle(o)}>{o}</FilterOption>
          ))}
        </>
      )}
    />
  )
}

// A list that comes from data (people, customers, languages) keeps the
// default search box above its options.
function SearchableFilterChipDemo() {
  const [value, setValue] = useState<string | null>(null)
  const people = ['Ada Lovelace', 'Alan Turing', 'Barbara Liskov', 'Edsger Dijkstra', 'Grace Hopper', 'Ken Thompson', 'Margaret Hamilton']
  return (
    <FilterChip
      size="sm"
      label="Created by"
      value={value}
      testId="debug-filter-chip-search"
      render={(close) => (
        <>
          <FilterOption selected={value == null} onClick={() => { setValue(null); close() }}>All</FilterOption>
          {people.map(p => (
            <FilterOption key={p} selected={value === p} onClick={() => { setValue(p); close() }}>{p}</FilterOption>
          ))}
        </>
      )}
    />
  )
}

// AddFilterMenu + FilterChip as the Tasks tab uses them: a chip shows only
// while its filter is set; the menu offers the others and opens the picked
// one's options right away.
function AddFilterMenuDemo({ size }: { size?: 'sm' | 'md' }) {
  const [values, setValues] = useState<Record<string, string | null>>({ status: null, priority: null })
  const OPTIONS: Record<string, { label: string; values: string[] }> = {
    status: { label: 'Status', values: ['Draft', 'In progress', 'Completed'] },
    priority: { label: 'Priority', values: ['Low', 'High'] },
  }
  const set = (key: string, value: string | null) => setValues(v => ({ ...v, [key]: value }))
  const options = (key: string) => (close: () => void) => (
    <>
      <FilterOption selected={values[key] == null} onClick={() => { set(key, null); close() }}>All</FilterOption>
      {OPTIONS[key].values.map(o => (
        <FilterOption key={o} selected={values[key] === o} onClick={() => { set(key, o); close() }}>{o}</FilterOption>
      ))}
    </>
  )
  const keys = Object.keys(OPTIONS)
  return (
    <div className="flex items-center gap-2">
      {keys.some(k => values[k] == null) && (
        <AddFilterMenu
          size={size}
          testId={`debug-add-filter-${size ?? 'sm'}`}
          filters={keys.filter(k => values[k] == null).map(k => ({ key: k, label: OPTIONS[k].label, options: options(k), searchable: false }))}
        />
      )}
      {keys.filter(k => values[k] != null).map(k => (
        <FilterChip key={k} size={size} label={OPTIONS[k].label} value={values[k]} testId={`debug-chip-${size ?? 'sm'}-${k}`} onRemove={() => set(k, null)} render={options(k)} searchable={false} />
      ))}
    </div>
  )
}

export default function DebugPage() {
  // Set after the PageHeader demo's own title (a parent's effect runs after its children's).
  usePageTitle('Component gallery')
  const [text, setText] = useState('')

  return (
    <TooltipProvider delay={200}>
      <PageContainer className="max-w-5xl pb-16">
        <div className="py-6">
          <h1 className="text-2xl font-normal text-gray-900 dark:text-gray-100">Component gallery</h1>
          <p className="mt-1 text-sm text-gray-500 dark:text-gray-400">
            Every shared component in one place. Toggle the theme in the header to check light/dark.
            Edit a component and it updates everywhere it's used.
          </p>
        </div>

        <Section
          title="Button"
        >
          {BUTTON_VARIANTS.map((variant) => (
            <Row key={variant} label={variant}>
              {BUTTON_SIZES.map((size) => (
                <Button key={size} variant={variant} size={size}>
                  {size}
                </Button>
              ))}
              <Button variant={variant} disabled>
                disabled
              </Button>
              <Button variant={variant} disabled disabledReason="Says why on hover and focus.">
                disabled, with reason
              </Button>
              <Button variant={variant} loading>
                loading
              </Button>
              <Button variant={variant} startIcon={<Search />}>
                start icon
              </Button>
              <Button variant={variant} endIcon={<ChevronDown />}>
                end icon
              </Button>
              <Button variant={variant} size="icon" aria-label="Search">
                <Search />
              </Button>
            </Row>
          ))}
          <Row label="icon sizes: icon / icon-sm / icon-xs">
            <Button variant="ghost" size="icon" aria-label="Search"><Search /></Button>
            <Button variant="ghost" size="icon-sm" aria-label="Search"><Search /></Button>
            <Button variant="ghost" size="icon-xs" aria-label="Search"><Search /></Button>
            <Button variant="outline" size="icon-toolbar" aria-label="Search"><Search /></Button>
          </Row>
          <Row label="color / hoverColor">
            <Button variant="ghost" color="muted" hoverColor="red">muted → red</Button>
            <Button variant="ghost" hoverColor="red">default → red</Button>
            <Button variant="outline" color="primary">primary (a toggle whose section holds something)</Button>
          </Row>
          <Row label="toggle: outline + aria-pressed (on / off)">
            <Button variant="outline" size="sm" aria-pressed={true}>Track changes</Button>
            <Button variant="outline" size="sm" aria-pressed={false}>Track changes</Button>
          </Row>
          <Row label="toggle inside a field: ghost icon + aria-pressed (on / off)">
            <Button variant="ghost" size="icon-xs" aria-pressed={true} aria-label="Match case"><Search /></Button>
            <Button variant="ghost" size="icon-xs" aria-pressed={false} aria-label="Match case"><Search /></Button>
          </Row>
          <Row label="CreateButton: a New … action in a page or section header">
            <CreateButton>New project</CreateButton>
            <CreateButton disabled disabledReason="Says why on hover and focus.">New template</CreateButton>
          </Row>
          <SubSection
            title="DeleteButton"
            description="Use this in any place where you need to delete an entity (components/ui/delete-button.tsx)."
          >
            <Row label="sizes / states">
              <DeleteButton onClick={() => {}} />
              <DeleteButton size="icon-xs" onClick={() => {}} />
              <DeleteButton disabled onClick={() => {}} />
              <DeleteButton loading onClick={() => {}} />
            </Row>
          </SubSection>
          <SubSection
            title="DuplicateButton"
            description="Use this in any place where you make an editable copy of an entity (components/ui/duplicate-button.tsx): always the copy icon and the name Duplicate. Icon-only in a list row (RowDuplicateAction in a table), withText in a page header or a form footer. Copying text to the clipboard is CopyLinkButton."
          >
            <Row label="icon / icon-xs / disabled / withText">
              <DuplicateButton onClick={() => {}} />
              <DuplicateButton size="icon-xs" onClick={() => {}} />
              <DuplicateButton disabled onClick={() => {}} />
              <DuplicateButton withText onClick={() => {}} />
            </Row>
          </SubSection>
          <SubSection
            title="RowAction / RowDuplicateAction / RowDeleteAction"
            description="Icon actions at the end of a clickable table row (components/list/RowAction.tsx): a ghost icon Button, a DuplicateButton or a DeleteButton, named by a tooltip and an aria-label. The click does not open the row. Used by the segmentation profile and file configuration lists."
          >
            <Row label="action / duplicate / delete">
              <TooltipProvider delay={200}>
                <RowAction label="Export SRX" onClick={() => {}} testId="debug-row-export"><Download /></RowAction>
                <RowDuplicateAction onClick={() => {}} testId="debug-row-duplicate" />
                <RowDeleteAction label="Delete Demo profile" onClick={() => {}} testId="debug-row-delete" />
              </TooltipProvider>
            </Row>
          </SubSection>
          <SubSection
            title="SegmentRowAction / SegmentRowActionBar"
            description="The compact text actions on the open segment's borders in the CAT editor: Clear on the translation, Split on the source (components/SegmentRowAction.tsx). 9px, filled on hover across the bar's full height. SegmentRowActionBar holds them, centred on the top border of a relative box, on its own fill and border, so it covers the row line it overlaps; placement='bottom' puts them on the bottom border, for the open row right under the sticky column header. The editor's boxes draw no border: the dashed ones here show where it is. Only there; everywhere else, Button."
          >
            <Row label="neutral / danger / disabled">
              <SegmentRowAction onClick={() => {}}>✂ Split</SegmentRowAction>
              <SegmentRowAction tone="danger" onClick={() => {}}>🧹 Clear</SegmentRowAction>
              <SegmentRowAction disabled onClick={() => {}}>🧹 Clear</SegmentRowAction>
            </Row>
            <Row label="bar on the source box / the translation box">
              <div className="relative w-56 rounded border border-dashed border-gray-300 dark:border-gray-700 bg-(--seg-editor-bg-readonly) px-2 py-1 text-sm">
                <SegmentRowActionBar>
                  <SegmentRowAction onClick={() => {}}>✂ Split</SegmentRowAction>
                </SegmentRowActionBar>
                Source text
              </div>
              <div className="relative w-56 rounded border border-dashed border-gray-300 dark:border-gray-700 bg-(--seg-editor-bg) px-2 py-1 text-sm">
                <SegmentRowActionBar>
                  <SegmentRowAction tone="danger" onClick={() => {}}>🧹 Clear</SegmentRowAction>
                </SegmentRowActionBar>
                Translation
              </div>
            </Row>
            <Row label="placement bottom">
              <div className="relative w-56 rounded border border-dashed border-gray-300 dark:border-gray-700 bg-(--seg-editor-bg) px-2 py-1 text-sm">
                <SegmentRowActionBar placement="bottom">
                  <SegmentRowAction tone="danger" onClick={() => {}}>🧹 Clear</SegmentRowAction>
                </SegmentRowActionBar>
                Translation
              </div>
            </Row>
          </SubSection>
          <SubSection
            title="OptionsMenu"
            description="A button that opens a menu of choices, each an icon, a label and an optional hint (components/ui/options-menu.tsx). The labelled button ends with a down arrow, which says it opens a menu; iconOnly is an icon with a tooltip, for a table row's icon actions. separated draws a line above an option. The TM browser's Import menu uses it; DownloadOptionsMenu (below) is its download form."
          >
            <Row label="label / icon-only / disabled">
              <OptionsMenu icon={Upload} label="Import" size="sm" options={DEBUG_MENU_OPTIONS} onSelect={() => {}} />
              <OptionsMenu icon={Upload} label="Import" options={DEBUG_MENU_OPTIONS} onSelect={() => {}} iconOnly variant="ghost" color="muted" hoverColor="muted" />
              <OptionsMenu icon={Upload} label="Import" size="sm" options={DEBUG_MENU_OPTIONS} onSelect={() => {}} disabled />
            </Row>
          </SubSection>
          <SubSection
            title="DownloadOptionsMenu"
            description="The Download button and its menu of choices: an OptionsMenu with the download icon, whose label says Downloading… while a download runs (components/ui/download-options-menu.tsx). iconOnly for a table row's icon actions, next to DeleteButton. DownloadMenu (files and jobs), AnalysisExportMenu (a saved analysis as CSV or XLSX) and TMExportMenu are built on it."
          >
            <Row label="label / icon-only / busy">
              <DownloadOptionsMenu options={DEBUG_DOWNLOAD_OPTIONS} onSelect={() => {}} />
              <DownloadOptionsMenu options={DEBUG_DOWNLOAD_OPTIONS} onSelect={() => {}} iconOnly variant="ghost" color="muted" hoverColor="muted" />
              <DownloadOptionsMenu options={DEBUG_DOWNLOAD_OPTIONS} onSelect={() => {}} busy />
            </Row>
            <Row label="without hints">
              <DownloadOptionsMenu options={DEBUG_DOWNLOAD_OPTIONS_NO_HINTS} onSelect={() => {}} iconOnly variant="ghost" color="muted" hoverColor="muted" />
            </Row>
          </SubSection>
          <SubSection
            title="ExpandButton"
            description="Opens a table in a full-window dialog (DialogContent size=&quot;full&quot;) with everything the page leaves out (components/ui/expand-button.tsx). The Tasks tab opens the whole task matrix; an opened analysis opens every count, as in its download."
          >
            <Row label="default / disabled">
              <ExpandButton onClick={() => {}} />
              <ExpandButton disabled />
            </Row>
          </SubSection>
          <SubSection
            title="SplitButton"
            description="One main action with a chevron joined to its right edge that opens a menu of related actions (components/ui/split-button.tsx). The CAT editor's Run QA: the main part runs QA, the chevron opens Download QA report. disabledReason turns both parts off with the reason on hover; menuBusy puts a spinner in place of the chevron while a menu action runs. A connection's Sync now, with Sync all files again behind the chevron, adds startIcon; loading puts a spinner in the main part and turns the chevron off."
          >
            <Row label="outline sm / busy / off with reason">
              <SplitButton label="QA (3)" tooltip="Run quality checks" onClick={() => {}} menuLabel="More QA actions">
                <DropdownMenuItem description="Runs QA, then downloads every finding as one HTML page.">
                  <Download className="size-4 text-gray-400 dark:text-gray-500" />
                  Download QA report
                </DropdownMenuItem>
              </SplitButton>
              <SplitButton label="Exporting..." onClick={() => {}} disabled menuBusy menuLabel="More QA actions">{null}</SplitButton>
              <SplitButton label="Run QA" onClick={() => {}} disabled disabledReason="This project has no QA profile." menuLabel="More QA actions">{null}</SplitButton>
            </Row>
            <Row label="default size, startIcon / loading">
              <SplitButton label="Sync now" startIcon={<RefreshCw />} size="default" onClick={() => {}} menuLabel="More sync actions">
                <DropdownMenuItem>Sync all files again</DropdownMenuItem>
              </SplitButton>
              <SplitButton label="Sync now" startIcon={<RefreshCw />} size="default" loading onClick={() => {}} menuLabel="More sync actions">
                <DropdownMenuItem>Sync all files again</DropdownMenuItem>
              </SplitButton>
            </Row>
          </SubSection>
          <SubSection
            title="PinButton"
            description="Pins a dashboard or chart to the person's Pinned view (components/charts/PinButton.tsx). Sits just before the dashboard's or chart's name and is always shown: an outline when not pinned, filled when pinned. Wire it with usePins(): <PinButton {...pins.chart(id)} subject={title} />."
          >
            <Row label="unpinned / pinned / icon-sm">
              <PinButton pinned={false} subject="Weekly words" onToggle={() => {}} />
              <PinButton pinned subject="Weekly words" onToggle={() => {}} />
              <PinButton pinned subject="Weekly words" size="icon-sm" onToggle={() => {}} />
            </Row>
          </SubSection>
          <SubSection
            title="TextLink"
            description="The inline link (components/ui/text-link.tsx): primary colour, underline on hover, and the size and weight of the text around it — never its own. `to` for a route, `href` for an outside URL or a download, `onClick` for an action that only looks like a link; `tone` for its colour — `muted` for the grey kind that must not compete with the page, `inherit` inside coloured text, a chip colour beside a chip — `underlined` for running text, and `newTab` to open in a new tab with the external-link icon, for a link out of a form holding unsaved input (`newTabIcon={false}` drops the icon, for a name in a table row such as a TM in a project's settings). Beside a picker, use OpenLinkButton instead. The only inline link: no hand-rolled text-primary hover:underline, and Button has no link variant."
          >
            <p className="text-sm">
              Body text with <TextLink to="/projects">a route</TextLink>, <TextLink href="https://openloc.com" target="_blank" rel="noopener noreferrer">an outside page</TextLink> and <TextLink onClick={() => toast('Clicked')}>an action</TextLink>.
            </p>
            <p className="mt-2 text-xs text-gray-500 dark:text-gray-400">
              A caption keeps its size: <TextLink to="/projects">a route</TextLink> · <TextLink tone="muted" to="/projects">a muted one</TextLink>.
            </p>
            <p className="mt-2 text-sm">
              In a new tab: <TextLink to="/memories" newTab>Main TM</TextLink> · without the icon: <TextLink to="/memories" newTab newTabIcon={false}>Main TM</TextLink> · in a sentence, where it breaks over lines: <TextLink to="/memories" newTab wrap>Main TM</TextLink>
            </p>
          </SubSection>
          <SubSection
            title="DescriptionList"
            description="A read-only list of labelled values (components/ui/description-list.tsx): grey labels sized to the longest one, the value beside each. The center alignment (align center) centers the list in its box with right-aligned labels, for a summary card (the About page); the default (the Store's connection and report) starts at the left. No hand-written <dl> grid."
          >
            <DescriptionList>
              <DescriptionItem label="Plan">Own content</DescriptionItem>
              <DescriptionItem label="Connected by">test@test.com</DescriptionItem>
            </DescriptionList>
            <div className="mt-4 rounded-md border p-4">
              <DescriptionList align="center">
                <DescriptionItem label="Website"><TextLink tone="muted" href="https://example.com" newTab>example.com</TextLink></DescriptionItem>
                <DescriptionItem label="Source code"><TextLink tone="muted" href="https://example.com" newTab>example.com/source</TextLink></DescriptionItem>
              </DescriptionList>
            </div>
          </SubSection>
          <SubSection
            title="OpenLinkButton"
            description="An icon-only link that opens a page in a new tab (components/ui/open-link-button.tsx): the external-link icon, muted, with the label as its tooltip and accessible name. It goes last on a picker's line and opens the picked thing — the TM profile, MT router, QA profile, segmentation profile and workflow in project settings. Use it where a text link would crowd the line."
          >
            <div className="flex items-center gap-3 text-sm">
              <span className="rounded-md border px-2 py-1">Marketing QA</span>
              <OpenLinkButton to="/quality" label="Open QA profile" />
            </div>
          </SubSection>
          <SubSection
            title="LinkedText"
            description="Text a person typed, with each http(s) address made an underlined TextLink that opens in a new tab (components/ui/linked-text.tsx). Not Markdown and not HTML. Used for the user's chat messages."
          >
            <p className="whitespace-pre-wrap text-sm">
              <LinkedText text={'The export fails on https://example.com/projects/12.\nSee *this* too: http://example.com/help'} />
            </p>
          </SubSection>
          <SubSection
            title="CopyLinkButton"
            description="Copies a URL and confirms on itself for two seconds (components/ui/copy-link-button.tsx). Use it wherever a view is shareable by link — a chart permalink, an invite. The clipboard call is guarded, so an insecure origin or a denied permission shows an error toast instead of failing silently."
          >
            <Row label="default / custom labels">
              <CopyLinkButton url="https://example.com/dashboards/1/charts/11?last_days=30" />
              <CopyLinkButton
                url="https://example.com/invite/abc"
                label="Copy invite link"
                toastMessage="Invite link copied"
              />
            </Row>
            <Row label="iconOnly">
              <CopyLinkButton iconOnly url="https://example.com/dashboards/1/charts/11" label="Copy link to this chart" />
            </Row>
          </SubSection>
          <SubSection
            title="AttachmentsField"
            description="Files attached to a form (components/issues/AttachmentsField.tsx): pick any number of files of any type; onAdd checks them against the limits with addAttachments. At most 10 files of 25 MB; each shows as a chip with its size and a remove button. Used by IssueTextField."
          >
            <AttachmentsFieldDemo />
          </SubSection>
          <SubSection
            title="IssueTextField"
            description="The text of an issue or a reply with its files (components/issues/IssueTextField.tsx). An image pasted, dropped or picked goes into the text at the cursor as ![name](upload:N); any other file joins the list. Used by the issue report form."
          >
            <IssueTextFieldDemo />
          </SubSection>
          <SubSection
            title="ChatBubble"
            description="A chat between two sides (components/ui/chat-bubble.tsx). ChatBubble align=end is the viewer's side, on the right in the primary tint; align=start the other side, on a card; every bubble is 85% of the width. author ('You' included) and meta (the time and any chip) share the top line, internal is a dashed frame, onReply a Reply button on hover or focus. ChatQuote is the message a reply answers: in the bubble with onOpen to scroll to it, over the box being typed in with onCancel, or missing when it is gone. ChatSystemLine is a line in the middle that is no one's message (a status change). Used by the issue conversation; click Reply on the first bubble."
          >
            <ChatBubbleDemo />
          </SubSection>
          <SubSection
            title="MentionTextField"
            description="A segment comment's text box (components/comments/MentionTextField.tsx). Typing @ lists the people who work on the segment (a vendor org as the org); arrows and Enter or a click pick one, and it sits in the text as a chip. The value is plain text with each mention as its token, @[user:42]. Used by the comment and reply boxes in the editor sidebar."
          >
            <MentionTextFieldDemo />
          </SubSection>
          <SubSection
            title="FileDropOverlay"
            description="The view over an area while files are dragged onto it (components/ui/file-drop-overlay.tsx), with an optional hint line. The area must be positioned; the view lets pointer events through, so the area keeps its own drop handlers. Pair it with useFileDrop. Used by the project page and the assistant panel."
          >
            <div className="relative h-32 max-w-lg rounded-xl border border-gray-200 dark:border-gray-800">
              <FileDropOverlay show label="Drop files to attach" hint="Up to 100 files per message" />
            </div>
          </SubSection>
        </Section>

        <Section
          title="Chip"
          description="THE colored label (components/ui/chip.tsx) — every status pill, provenance marker and role tag in the app. Five colors, three sizes, an optional icon. ChipButton is the same chip as a click target (the Tasks legend, QA severity choices, a proposed due date): pointer, a stronger ring and fill on hover, focus ring."
        >
          <Row label="colors">
            {CHIP_COLORS.map((color) => (
              <Chip key={color} color={color}>
                {color}
              </Chip>
            ))}
          </Row>
          <Row label="fill outline">
            {CHIP_COLORS.map((color) => (
              <Chip key={color} color={color} fill="outline">
                {color}
              </Chip>
            ))}
          </Row>
          <Row label="fill soft">
            {CHIP_COLORS.map((color) => (
              <Chip key={color} color={color} fill="soft">
                {color}
              </Chip>
            ))}
          </Row>
          <Row label="ChipButton">
            {CHIP_COLORS.map((color) => (
              <ChipButton key={color} color={color} onClick={() => {}}>
                {color}
              </ChipButton>
            ))}
          </Row>
          <Row label="ChipButton pressed">
            {CHIP_COLORS.map((color) => (
              <ChipButton key={color} color={color} pressed onClick={() => {}}>
                {color}
              </ChipButton>
            ))}
          </Row>
          <Row label="sizes">
            <Chip color="blue" size="small">small</Chip>
            <Chip color="blue">default</Chip>
            <Chip color="blue" size="large">large</Chip>
          </Row>
          <Row label="with icon">
            {CHIP_COLORS.map((color) => (
              <Chip key={color} color={color} icon={<Check />}>
                {color}
              </Chip>
            ))}
          </Row>
          <SubSection
            title="Surface tints"
            description="chipSurfaceClass(color): the same five colors as a background for a surface bigger than a chip — a task-matrix cell. A chip stays readable on top through its ring. chipStripeClass(color) adds the state at full strength as a before: stripe on the surface's edge. chipSurfaceHoverClass(color) is the surface one step deeper, for a tinted row's hover (the Tasks tab's step tables)."
          >
            <Row label="surfaces">
              {CHIP_COLORS.map((color) => (
                <div key={color} className={`relative flex h-12 w-28 items-center justify-center overflow-hidden rounded-md border border-gray-200 before:absolute before:inset-y-0 before:left-0 before:w-0.5 dark:border-gray-800 ${chipSurfaceClass(color)} ${chipStripeClass(color)}`}>
                  <Chip color={color} size="small">{color}</Chip>
                </div>
              ))}
            </Row>
          </SubSection>
          <SubSection
            title="Pre-defined chips"
            description="Named chips, defined once in components/ui/chip-presets.tsx. Only presets get the reserved hues."
          >
            <Row label="workflow step type">
              <HumanStepChip />
              <HybridStepChip />
              <AIStepChip />
              <PretranslateStepChip />
            </Row>
            <Row label="org kind">
              <VendorOrgChip />
            </Row>
            <Row label="integration source">
              <PreinstalledChip />
              <IntegrationBuiltInChip />
            </Row>
            <Row label="Store review">
              <ExtensionTierChip tier="verified" />
              <SourceReviewedChip />
            </Row>
            <Row label="member state">
              <MemberDisabledChip />
              <MemberEmailChangedChip />
            </Row>
            <Row label="term domain">
              <TermPreferredChip />
              <TermOtherDomainChip />
            </Row>
          </SubSection>
        </Section>

        <Section
          title="SegmentStatusIcon"
          description="The CAT editor's Status column icons, in components/SegmentStatusIcon.tsx. Colour is the state (yellow not confirmed, green approved, grey a previous step's state); the sparkles mean no person approved it. Hover an icon for its name."
        >
          <Row label="this step">
            <SegmentStatusIcon kind="draft" label="Draft" />
            <SegmentStatusIcon kind="approved" label="Approved" />
            <SegmentStatusIcon kind="machine_approved" label="Auto-approved" />
            <SegmentStatusIcon kind="machine_approved" label="Confirmed by assistant" />
          </Row>
          <Row label="previous step">
            <SegmentStatusIcon kind="machine_approved" label="Auto-approved in the previous step." history />
          </Row>
          <Row label="last column: icon / unlock button">
            <LockIcon />
            <LockIcon onUnlock={() => {}} />
          </Row>
        </Section>

        <Section
          title="SelectionBar"
          description="The bar above a selectable list once something is selected (components/list/SelectionBar.tsx): what is selected, a clear button, then the actions. Used by the Tasks matrix, the Files table and the CAT editor's segment selection. Separate action groups with SelectionBarDivider. The list's header checkbox is SelectAllCheckbox (components/list/SelectAllCheckbox.tsx); a row's is RowSelectCheckbox (components/list/RowSelectCheckbox.tsx)."
        >
          <Row label="with actions">
            <div className="w-full max-w-xl">
              <SelectionBar label="3 files selected" onClear={() => {}} testIdPrefix="debug">
                <Button variant="outline" size="xs">Download</Button>
                <SelectionBarDivider />
                <Button variant="destructive" size="xs">Delete</Button>
              </SelectionBar>
            </div>
          </Row>
          <Row label="SelectAllCheckbox">
            <SelectAllCheckbox checked={false} indeterminate={false} onChange={() => {}} aria-label="None selected" />
            <SelectAllCheckbox checked={false} indeterminate onChange={() => {}} aria-label="Some selected" />
            <SelectAllCheckbox checked indeterminate={false} onChange={() => {}} aria-label="All selected" />
          </Row>
          <Row label="RowSelectCheckbox">
            <RowSelectCheckbox checked={false} onChange={() => {}} aria-label="Row not selected" />
            <RowSelectCheckbox checked onChange={() => {}} aria-label="Row selected" />
          </Row>
        </Section>

        <Section
          title="SubNav"
          description="Tabs between sibling pages under a PageHeader (components/layout/SubNav.tsx). One route per tab; mark the index tab `end`. A `disabled` tab shows but cannot be followed; `disabledReason` is its tooltip."
        >
          <Row label="two tabs">
            <SubNav
              className="mb-0 w-96"
              items={[
                { to: '/debug', label: 'Gallery', end: true },
                { to: '/debug/second', label: 'Second tab' },
              ]}
            />
          </Row>
          <Row label="disabled tab">
            <SubNav
              className="mb-0 w-96"
              items={[
                { to: '/debug/tasks', label: 'Tasks', disabled: true, disabledReason: 'Upload a file to create tasks.' },
                { to: '/debug', label: 'Files', end: true },
                { to: '/debug/history', label: 'History' },
              ]}
            />
          </Row>
        </Section>

        <Section
          title="Combobox"
          description="Use this for every field where the user picks one entry from a list (components/ui/combobox.tsx). Never a native <select>. searchable={false} drops the search field for a short fixed list (a two-way setting). triggerDisplay set to chip narrows the closed field to the pick's chip; an option with no chip still reads as its label. aria-invalid gives the field the red frame an Input shows for a validation error — never a border colour through className."
        >
          <Row label="default"><EngineComboboxDemo /></Row>
          <Row label="clearable"><EngineComboboxDemo clearable /></Row>
          <Row label="actions"><EngineActionsDemo /></Row>
          <Row label="disabled">
            <Combobox value="deepl" onChange={() => {}} options={DEMO_ENGINES} disabled className="w-64" />
          </Row>
          <Row label="chip only"><EngineChipTriggerDemo /></Row>
          <Row label="two lines"><PeopleComboboxDemo /></Row>
          <Row label="no search"><EngineComboboxDemo searchable={false} /></Row>
          <Row label="invalid">
            <Combobox value="" onChange={() => {}} options={DEMO_ENGINES} placeholder="Engine…" aria-invalid className="w-64" />
          </Row>
          <SubSection
            title="MultiCombobox"
            description="Use this when the user picks several entries from a list (same file). The picks sit as chips inside the field, and are pinned above the list when it opens. An option's group lists it with its group, a line between groups (orgs, then people); with groups, picks stay in their group, not pinned on top. anyLabel adds an Any option that stands alone: an empty list shows it and means any (source languages, a member's steps and domains)."
          >
            <Row label="default"><EngineMultiDemo /></Row>
            <Row label="wrap"><EngineMultiDemo wrap /></Row>
            <Row label="anyLabel"><AnyMultiDemo /></Row>
            <Row label="groups">
              <GroupedMultiDemo />
            </Row>
            <Row label="invalid">
              <MultiCombobox value={[]} onChange={() => {}} options={DEMO_ENGINES} placeholder="Engines…" aria-invalid className="w-64" />
            </Row>
          </SubSection>
        </Section>

        <Section
          title="CustomerLabel"
          description="Read-only customer display (components/customer/CustomerLabel.tsx), the display counterpart to CustomerSelect. Three states from the customers cache: None (unset), the customer name, or a rose '(deleted)' when the id no longer resolves."
        >
          <Row label="unset"><CustomerLabel id={null} /></Row>
          <Row label="deleted (unknown id)"><CustomerLabel id={999999} /></Row>
        </Section>

        <Section
          title="DropdownMenu"
          description="Action menu (navigate, sign out, per-row actions) — components/ui/dropdown-menu.tsx, wrapping base-ui Menu."
        >
          <Row label="dropdown">
            <DropdownMenu>
              <DropdownMenuTrigger className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm border border-gray-200 dark:border-gray-800 hover:bg-gray-100 dark:hover:bg-gray-800 transition-colors">
                Account
                <ChevronDown className="w-3.5 h-3.5" />
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuItem><Settings className="w-4 h-4" />Settings</DropdownMenuItem>
                <DropdownMenuItem><Building2 className="w-4 h-4" />Organization settings</DropdownMenuItem>
                {/* A link item opens with a middle click or in a new tab like any link. */}
                <DropdownMenuLinkItem href="/docs" target="_blank" rel="noopener noreferrer"><BookOpen className="w-4 h-4" />Help (link item)</DropdownMenuLinkItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem className="text-red-600 dark:text-red-400"><LogOut className="w-4 h-4" />Sign out</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </Row>
          <Row label="with description">
            {/* Two-line items: a title row and a grey line explaining it. */}
            <DropdownMenu>
              <DropdownMenuTrigger className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm border border-gray-200 dark:border-gray-800 hover:bg-gray-100 dark:hover:bg-gray-800 transition-colors">
                Take a tour
                <ChevronDown className="w-3.5 h-3.5" />
              </DropdownMenuTrigger>
              <DropdownMenuContent className="w-80">
                <DropdownMenuItem description="Every page, from projects to the editor.">Product overview</DropdownMenuItem>
                <DropdownMenuItem description="Needs the assistant.">
                  <span className="flex-1 truncate">Set up AI review</span>
                  <Chip size="small" color="grey">Guided</Chip>
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </Row>
          <Row label="searchable">
            {/* For a menu whose entries follow the data. Each item matches on
                its `label`, so the role beside a name is not searched. What is
                not a choice goes in `status`, under the search box. */}
            <DropdownMenu searchable>
              <DropdownMenuTrigger className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm border border-gray-200 dark:border-gray-800 hover:bg-gray-100 dark:hover:bg-gray-800 transition-colors">
                Assign
                <ChevronDown className="w-3.5 h-3.5" />
              </DropdownMenuTrigger>
              <DropdownMenuContent
                className="w-64"
                status={
                  <span className="flex items-center justify-between gap-2">
                    Could not load the latest list.
                    <Button variant="outline" size="xs" className="shrink-0">Try again</Button>
                  </span>
                }
              >
                {['Ada Lovelace', 'Alan Turing', 'Grace Hopper', 'Edsger Dijkstra', 'Barbara Liskov', 'Donald Knuth', 'Margaret Hamilton', 'Tim Berners-Lee', 'Katherine Johnson', 'Linus Torvalds', 'Radia Perlman', 'Dennis Ritchie'].map(name => (
                  <DropdownMenuItem key={name} label={name}>
                    <span className="truncate">{name}</span>
                    <span className="ml-auto text-xs font-normal text-gray-400">Linguist</span>
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenu>
          </Row>
          <Row label="labelled group">
            {/* A menu that mixes an action with a set of toggles needs a heading
                over the toggles, or they read as options for the action above.
                GroupLabel only works inside a Group — Base UI throws without
                one — so the two always travel together. */}
            <DropdownMenu>
              <DropdownMenuTrigger className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm border border-gray-200 dark:border-gray-800 hover:bg-gray-100 dark:hover:bg-gray-800 transition-colors">
                Edit
                <ChevronDown className="w-3.5 h-3.5" />
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuItem>Rename</DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuGroup>
                  <DropdownMenuLabel>Filters</DropdownMenuLabel>
                  <DropdownMenuCheckboxItem checked>Date range</DropdownMenuCheckboxItem>
                  <DropdownMenuCheckboxItem>Customer</DropdownMenuCheckboxItem>
                </DropdownMenuGroup>
                <DropdownMenuSeparator />
                {/* Pick one: the account menu's organization and its test organization. */}
                <DropdownMenuRadioGroup defaultValue="org">
                  <DropdownMenuRadioItem value="org">Example Org</DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="test">Example Org test</DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
              </DropdownMenuContent>
            </DropdownMenu>
          </Row>
          <Row label="submenu">
            {/* An action that needs a target opens a second list beside it,
                instead of spelling out "Move to X" for every X in one flat list. */}
            <DropdownMenu>
              <DropdownMenuTrigger className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-md text-sm border border-gray-200 dark:border-gray-800 hover:bg-gray-100 dark:hover:bg-gray-800 transition-colors">
                Move or copy
                <ChevronDown className="w-3.5 h-3.5" />
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuSub>
                  <DropdownMenuSubTrigger>Move to</DropdownMenuSubTrigger>
                  <DropdownMenuSubContent>
                    <DropdownMenuGroup>
                      <DropdownMenuLabel>Shared</DropdownMenuLabel>
                      <DropdownMenuItem>Operations</DropdownMenuItem>
                      <DropdownMenuItem>Quality</DropdownMenuItem>
                    </DropdownMenuGroup>
                  </DropdownMenuSubContent>
                </DropdownMenuSub>
                <DropdownMenuSub>
                  <DropdownMenuSubTrigger>Copy to</DropdownMenuSubTrigger>
                  <DropdownMenuSubContent>
                    <DropdownMenuItem>My scratch</DropdownMenuItem>
                  </DropdownMenuSubContent>
                </DropdownMenuSub>
              </DropdownMenuContent>
            </DropdownMenu>
          </Row>
        </Section>


        <Section
          title="Badge"
          description="The shadcn Badge primitive — the theme-token lozenge, for counts and inline actions. It tints from bg-primary / bg-secondary / bg-destructive, never from a Tailwind palette; anything that picks a palette color is a Chip (above), and a Badge carrying palette classes in its className is an ESLint error."
        >
          <Row label="variants">
            <Badge variant="default">default</Badge>
            <Badge variant="secondary">secondary</Badge>
            <Badge variant="outline">outline</Badge>
            <Badge variant="destructive">destructive</Badge>
            <Badge variant="ghost">ghost</Badge>
          </Row>
          <Row label="count">
            <Badge variant="count">3</Badge>
            <Badge variant="count">99+</Badge>
          </Row>
          <Row label="count-primary: how many settings are on, not an alert">
            <Badge variant="count-primary">2</Badge>
          </Row>
          <Row label="pinned: a count on the corner of its (relative) control">
            <Button variant="outline" size="icon-toolbar" aria-label="More filters" className="relative">
              <ListFilter className="size-3.5" />
              <Badge variant="count-primary" pinned>2</Badge>
            </Button>
          </Row>
        </Section>

        <Section title="Input & textarea" description="The text-field primitives (components/ui/input.tsx, textarea.tsx) — the only way to render a text field, never a raw <input>/<textarea>.">
          <Row label="input">
            <Input placeholder="Placeholder" className="w-64" value={text} onChange={(e) => setText(e.target.value)} />
            <Input placeholder="Disabled" className="w-40" disabled />
            <Input defaultValue="Invalid" className="w-36" aria-invalid />
          </Row>
          <Row label="">
            <Input placeholder="With icon and button" className="w-56" icon={<Search />} action={<Button variant="ghost" size="icon-xs" aria-label="Options"><SlidersHorizontal /></Button>} />
            <Input defaultValue="No clear button" className="w-44" clearable={false} />
            <Input defaultValue="Seamless" className="w-40" variant="seamless" />
          </Row>
          <Row label="textarea">
            <Textarea placeholder="Multi-line…" className="w-64" rows={3} />
            <Textarea placeholder="Disabled" className="w-40" rows={3} disabled />
          </Row>
          <Row label="">
            {/* `action` sits on its own row along the bottom edge, never inline —
                it would otherwise crowd the text. */}
            <Textarea
              placeholder="With an action row"
              className="w-64"
              rows={3}
              action={<Button size="xs" variant="outline">Send</Button>}
            />
            <Textarea defaultValue="Seamless" className="w-40" rows={3} variant="seamless" />
            <Textarea placeholder="Drop files here" className="w-40" rows={3} dropTarget />
            <Textarea placeholder="No focus ring (click me)" className="w-40" rows={3} focus="none" />
          </Row>
        </Section>

        <Section title="Search options" description="The search options under a search field (components/SearchOptions.tsx): Search in as a small ChoiceToggle, then the match checkboxes. The TM browser shows them inline, with Exact. The (?) opens the regex cheat sheet for each search.">
          <SearchOptionsDemo />
        </Section>

        <Section title="InlineNameField" description="Name + pencil bound to react-hook-form (components/list/InlineNameField.tsx). Edits in place with a seamless field, and commits with the form. (Overlaps EditableTitle — a consolidation candidate.)">
          <Row label="inline name"><InlineNameFieldDemo /></Row>
        </Section>

        <Section title="InlineCreateForm" description="A list page's short create form (components/ui/inline-create-form.tsx): its FormFields in one row aligned at the top, then Create and Cancel, lined up with the inputs by a label-high FormFieldLabelSpacer. The error under a field moves nothing; Escape cancels. Leave the name empty to see it.">
          <Row label="create"><InlineCreateFormDemo /></Row>
        </Section>

        <Section title="InlineRenameField" description="Input plus rename-in-place behaviour for list rows (components/list/InlineRenameField.tsx). Enter submits, Esc cancels, blur submits, and clicks never reach the row underneath.">
          <Row label="rename"><InlineRenameDemo /></Row>
        </Section>

        <Section title="CodeBlock" description="Read-only code or request text (components/ui/code-block.tsx): monospace, framed, height-capped with its own scroll. wrap folds long lines for prose and prompts; without it JSON keeps its indentation. Used by the prompt previews, Output format and the LLM log.">
          <Row label="json"><CodeBlock>{JSON.stringify({ results: { 1: { id: '36', target: 'Hallo' } } }, null, 2)}</CodeBlock></Row>
          <Row label="wrap"><CodeBlock wrap>Return exactly one result per input segment, echoing each &quot;id&quot; verbatim. A long line folds instead of scrolling sideways.</CodeBlock></Row>
        </Section>

        <Section title="EditableTitle" description="A name + pencil that swaps to InlineRenameField (components/list/EditableTitle.tsx), shared by every detail-page breadcrumb. A long name truncates to a tooltip; canEdit={false} drops the pencil, which is how list rows show a name that must not overflow.">
          <Row label="editable"><EditableTitleDemo /></Row>
          <Row label="read-only"><EditableTitle name="No pencil (canEdit=false)" canEdit={false} className="text-xl font-semibold text-gray-900 dark:text-gray-100" /></Row>
        </Section>

        <Section title="DeadlinePicker" description="One deadline (components/ui/deadline-picker.tsx), built on DateTimePicker. It holds a UTC ISO string, shows it in the app&apos;s zone (Settings → Date and time), and offers a zone selector for entering a time in another zone — that choice is not kept, the next open is back in the app&apos;s zone. Edits are held while the popover is open and committed once on close. variant=&quot;chip&quot; (default) is the chip the rest of the app shows for a deadline, reading &quot;Set due date&quot; when unset, with Clear inside the popover — used on each workflow step&apos;s row and each per-language override. variant=&quot;field&quot; is a form field with the clear X — used for the project deadline.">
          <Row label="unset"><DeadlinePickerDemo /></Row>
          <Row label="set"><DeadlinePickerDemo initial="2026-07-15T17:00:00Z" /></Row>
          <Row label="field"><DeadlinePickerDemo variant="field" initial="2026-07-15T17:00:00Z" /></Row>
          <Row label="disabled"><DeadlinePicker value="2026-07-15T17:00:00Z" onChange={() => {}} disabled aria-label="Demo deadline" /></Row>
        </Section>

        <Section title="WorkflowDeadlines" description="When each workflow step is due (components/workflow/WorkflowDeadlines.tsx). A project's jobs are one file per target language, so a step can be due on a different date per language; the step's own deadline covers every language without one, and the project's covers a step without one. WorkflowStepsWithDeadlines puts each step&apos;s deadline at the right end of the step&apos;s own row (the New Project wizard and a project&apos;s attached workflow); the globe beside it opens a row per override — the languages it covers and the date they share. The globe turns primary while any language carries its own date. Without onChange the list is read-only (a project's Workflow tab before Edit steps): dates as chips, and on a step where a language has a date of its own the chip carries their number and opens a card that lists them (StepDateChip). AI steps get no deadline — they run by themselves. A read-only list whose steps differ per target language gets Show steps for above it (StepLanguageSwitch): one language&apos;s steps, numbered as its jobs walk them, a step it skips left out, and that language&apos;s own dates. From seven target languages the switch is one searchable Combobox instead of a button per language.">
          <Row label="with steps"><div className="w-full max-w-2xl"><WorkflowStepsWithDeadlinesDemo /></div></Row>
          <Row label="read-only"><div className="w-full max-w-2xl"><WorkflowStepsWithDeadlinesReadOnlyDemo /></div></Row>
          <Row label="read-only, steps per language"><div className="w-full max-w-2xl"><WorkflowStepsPerLanguageDemo /></div></Row>
          <Row label="read-only, 7+ languages"><div className="w-full max-w-2xl"><WorkflowStepsPerLanguageDemo targetLanguages={['de', 'fr', 'es', 'it', 'ja', 'ko', 'pt-br', 'zh-cn']} /></div></Row>
        </Section>

        <Section title="DateTimePicker" description="react-day-picker in the app's tokens (components/ui/date-picker.tsx), in a popover. DeadlinePicker (above) and the job list's bulk Set deadline are built on it. It holds an instant (Date), shown in the app's time zone (Settings → Date and time) unless timeZone says otherwise; onTimeZoneChange adds a zone selector — switching zones keeps the wall-clock time, and the field adds the zone's offset while it differs from the app's. presets are any list of { label, resolve(now) }; lib/date-presets.ts has daysFromNow, businessDaysFromNow and hoursFromNow (rounded up to the next hour unless `at` sets a time).">
          <Row label="datetime"><DateTimePickerDemo /></Row>
          <Row label="+ presets"><DateTimePickerDemo presets="deadline" disablePast /></Row>
          <Row label="time zone"><DateTimePickerDemo withTimeZone /></Row>
          <Row label="time zone + presets"><DateTimePickerDemo presets="eod" withTimeZone defaultTime="17:00" disablePast /></Row>
          <Row label="disabled"><DateTimePicker value={new Date('2026-07-15T09:30:00Z')} onChange={() => {}} disabled /></Row>
        </Section>

        <Section title="Tooltip" description="Hover to reveal. Wrap in a TooltipProvider (this page already does).">
          <Row label="tooltip">
            <Tooltip>
              <TooltipTrigger render={<Button variant="outline">Hover me</Button>} />
              <TooltipContent>Tooltip content</TooltipContent>
            </Tooltip>
          </Row>
        </Section>

        <Section title="Hint" description="The hover hint for any element (components/ui/tooltip.tsx): the element itself is the trigger, an empty label shows no tooltip. Button, Chip and ChipButton take a `tooltip` prop instead; DOM built outside React sets data-tooltip. Never a native title attribute.">
          <Row label="Hint">
            <Hint label="Created on 3 May 2026, 14:05"><span className="text-sm text-muted-foreground">3 May</span></Hint>
          </Row>
          <Row label="Button tooltip">
            <Button size="icon" variant="ghost" tooltip="Rename" data-testid="gallery-button-tooltip"><Pencil /></Button>
          </Row>
          <Row label="data-tooltip">
            {/* DOM built outside React (editor decorations) and markers repeated in segment text carry the attribute; the one DataTooltipLayer shows it. */}
            <span data-tooltip="Thin space" tabIndex={0} className="rounded bg-muted px-1 text-sm" data-testid="gallery-data-tooltip">a b</span>
          </Row>
        </Section>

        <Section title="RelativeTime" description="A time as people say it, “3 hours ago”, with the exact date and time in a hint (components/ui/relative-time.tsx), in the person's date and time format. Used by the integration pages' sync lists.">
          <Row label="Relative time">
            <span className="text-sm" data-testid="gallery-relative-time"><RelativeTime at="2026-05-03T14:05:00Z" /></span>
          </Row>
        </Section>

        <Section title="TruncatedText" description="Text that truncates to its width and shows the full text in a tooltip only while the ellipsis hides something (components/ui/truncated-text.tsx). EditableTitle and every Combobox option use it; useClipped is the measuring hook alone, for a trigger wider than the cut text (ProviderModelChip). focusable makes it a tab stop where no surrounding control takes focus; lines={2} wraps to two lines before the ellipsis.">
          <Row label="cut short">
            <div className="w-48"><TruncatedText focusable>Olivia Owner (owner@a-very-long-domain.example.com)</TruncatedText></div>
          </Row>
          <Row label="fits (no tooltip)">
            <div className="w-48"><TruncatedText focusable>Short name</TruncatedText></div>
          </Row>
          <Row label="lines={2}">
            <div className="w-48"><TruncatedText focusable lines={2}>Exported DOCX loses the table borders when the source has merged cells</TruncatedText></div>
          </Row>
        </Section>

        <Section title="FitList" description="Names on one line, as many as fit the width, then a +N chip whose tooltip lists them all (components/ui/fit-list.tsx). The first name always shows, cut with an ellipsis when it is too wide. useFitCount is the measuring hook alone; the multi-select Combobox uses it for its chips. The Portal names a project by its files with it.">
          <Row label="wide">
            <div className="w-96"><FitList items={['report.docx', 'manual.md', 'release notes.txt', 'faq.html', 'terms.docx']} /></div>
          </Row>
          <Row label="narrow">
            <div className="w-48"><FitList items={['report.docx', 'manual.md', 'release notes.txt', 'faq.html', 'terms.docx']} /></div>
          </Row>
          <Row label="one long name">
            <div className="w-48"><FitList items={['a very long file name that does not fit.docx']} /></div>
          </Row>
        </Section>

        <Section
          title="Popover"
          description="Click-to-open card (components/ui/popover.tsx, base-ui). PopoverTitle + PopoverDescription wire the popup's aria labels — never a hand-rolled <p>. size=default is the form-ish card; size=compact is the dense info bubble (tighter padding, 12px text, semibold title) used by the QA finding dot, the regex help and the sidebar customizer."
        >
          <Row label="default">
            <Popover>
              <PopoverTrigger render={<Button variant="outline">Open</Button>} />
              <PopoverContent align="start">
                <PopoverTitle>Popover title</PopoverTitle>
                <PopoverDescription>A short explanation goes here, in the default 14px body.</PopoverDescription>
              </PopoverContent>
            </Popover>
          </Row>
          <Row label="compact">
            <Popover>
              <PopoverTrigger render={<Button variant="outline" size="sm">Open compact</Button>} />
              <PopoverContent align="start" size="compact">
                <PopoverTitle>Compact title</PopoverTitle>
                <PopoverDescription>Dense body for hover-style info cards.</PopoverDescription>
              </PopoverContent>
            </Popover>
          </Row>
        </Section>

        <Section
          title="FilterChip"
          description="Shared popover filter chip (components/list) used by ProjectFilterBar and the project page's Tasks and Files filters. LanguageFilterChip is the one for a source or target language: All, then every language the org knows, or only the codes given (the languages with a hit), the current pick always listed. Trigger shows label + active value; picking an option closes the popover. Two sizes: sm (26px, default) and md (30px, matches the h-input form-control height for bars that sit next to a search box). onRemove adds an × that takes the chip off a bar where the user picks which filters show; a removable md chip stays 30px. A chip that holds several values marks its options multi: each toggles, shows a check and leaves the popover open (the project list's Deadline filter). The options sit under a search box by default (FilterOptions, also in AddFilterMenu); a short fixed list such as a status passes searchable={false}. FilterOptionGroup heads a run of options (Organizations, People) or draws a line above it, and steps aside while a search is typed. defaultLabel names a filter's own default in the idle frame (Status: Active) instead of 'All'. AddFilterMenu (components/list) is that bar's add button, drawn with the idle chip frame (FILTER_CHIP_IDLE_FRAME) and the chips' size: it lists the filters not set and opens the picked one's options right away, so a chip appears only once a value is picked (the Tasks tab); a back arrow returns to the list. Passed every filter with active on the ones in use, it stays on a filter after a pick, so several values can be ticked, and goes once every filter is in use."
        >
          <Row label="sm (26px, default)">
            <FilterChipDemo size="sm" />
          </Row>
          <Row label="removable (onRemove)">
            <FilterChipDemo size="sm" removable />
          </Row>
          <Row label="several values (multi)">
            <MultiFilterChipDemo />
          </Row>
          <Row label="search (the default)">
            <SearchableFilterChipDemo />
          </Row>
          <Row label="AddFilterMenu">
            <AddFilterMenuDemo />
          </Row>
          <Row label="default value (defaultLabel)">
            <DefaultLabelFilterChipDemo />
          </Row>
          <Row label="groups (FilterOptionGroup)">
            <GroupedFilterChipDemo />
          </Row>
          <Row label="md (30px, h-input)">
            <div className="flex items-center gap-2">
              <FilterChipDemo size="md" />
              <Input placeholder="…next to a 30px input" className="text-sm max-w-[220px]" />
            </div>
          </Row>
          <Row label="LanguageFilterChip (codes)">
            <LanguageFilterChipDemo />
          </Row>
          <Row label="md removable (stays 30px)">
            <FilterChipDemo size="md" removable />
          </Row>
          <Row label="AddFilterMenu md (the project list)">
            <AddFilterMenuDemo size="md" />
          </Row>
          <Row label="AddFilterMenu, several values (active)">
            <MultiAddFilterMenuDemo />
          </Row>
        </Section>

        <Section
          title="AssetFilterBar"
          description="The filter row of the lists fetched whole and filtered in the browser (components/list): TMs, TM profiles, term bases and file configurations. A name search box that narrows the list as you type (kept in ?q=, total hides the row for an empty, unfiltered list) with its optional .* Regex toggle inside the box (RegexSearchHelp with toggle: a click turns it on, a hover shows the cheat sheet; ?regex=1; a pattern that does not compile says so and matches nothing, and useNameMatch stops one that runs past a second in its Web Worker with Pattern too slow), then the optional Created by chip (shown with 2+ creators or an active value), the optional filters behind the filter icon (MoreFilters: Customer, Source, Target on the lists; each set one shows as a removable chip) and Clear filters. useAssetFilters keeps them all in the URL. end puts an element at the right end of the row (the file configurations list's Expand all)."
        >
          <Row label="with Created by, a filter behind the icon + Clear filters">
            <AssetFilterBarDemo withCreator />
          </Row>
          <Row label="search + Regex only (TM profiles)">
            <AssetFilterBarDemo />
          </Row>
        </Section>

        <Section
          title="ClearFiltersButton & LoadMoreButton"
          description="List footers and filter-bar ends (components/list). ClearFiltersButton ends a filter bar with 'Clear filters (N)' and renders nothing while no filter is active. LoadMoreButton is the footer of a cursor-paged list: nothing without a next page, disabled with 'Loading…' while it loads; size sm inside a tab."
        >
          <Row label="ClearFiltersButton (count 2)">
            <ClearFiltersButton count={2} onClear={() => {}} testId="debug-clear-filters" />
          </Row>
          <Row label="LoadMoreButton (idle / loading / sm)">
            <div className="flex items-start gap-4">
              <LoadMoreButton hasNextPage isFetchingNextPage={false} onLoadMore={() => {}} testId="debug-load-more" />
              <LoadMoreButton hasNextPage isFetchingNextPage onLoadMore={() => {}} testId="debug-load-more-busy" />
              <LoadMoreButton size="sm" hasNextPage isFetchingNextPage={false} onLoadMore={() => {}} testId="debug-load-more-sm" />
            </div>
          </Row>
        </Section>

        <Section
          title="NameCell"
          description="A table's first cell in two lines (components/list/NameCell.tsx): the name, an optional chip after it, and a quiet second line such as an email or a count. Both lines truncate. Built from spans, so it may sit inside a button that opens the row. The People lists use it."
        >
          <Row label="name over email / with a chip">
            <div className="flex w-72 flex-col gap-3">
              <NameCell name="Pat Manager" sub="pm@example.com" />
              <NameCell name="Rita Customer" sub="rita@example.com" chip={<Chip size="small">Disabled</Chip>} />
            </div>
          </Row>
        </Section>

        <Section
          title="Pagination"
          description="Numbered pages under a list whose total is known (ui/pagination.tsx): Previous, the first and last page, the current page and its neighbours with … between, Next. Nothing for one page. The Members tab uses it, with the page in the URL; a long list without a total uses LoadMoreButton."
        >
          <Row label="page 1 of 3">
            <Pagination page={1} pageCount={3} onPageChange={() => {}} testId="debug-pages-short" />
          </Row>
          <Row label="page 6 of 12">
            <Pagination page={6} pageCount={12} onPageChange={() => {}} testId="debug-pages-long" />
          </Row>
        </Section>

        <Section
          title="PagedTable"
          description="The body of a flush SettingsCard holding a numbered list (components/list/PagedTable.tsx), with usePagedQuery (hooks/usePagedQuery.ts) for the page in the URL. A placeholder while the first page loads, the error with Retry, the empty message, or the table wall to wall with Pagination under it; a page past the end goes back to page 1. The Members tab's Members, Vendors and Accepted invites lists use it."
        >
          <Row label="23 rows, ten a page">
            <PagedTableDemo />
          </Row>
          <Row label="empty">
            <PagedTableDemo empty />
          </Row>
        </Section>

        <Section
          title="SpecChart"
          description="Every chart in the app (components/charts/SpecChart.tsx): dashboards, chart pages, shared links, the assistant. A pie, or a chart split by a dimension, gets a legend under it (ChartLegend): hover or focus an entry to highlight it, click to hide it, click again to show it. A pie's tooltip lists every slice with its value and its share of what is still shown."
        >
          <Row label="pie">
            <div className="w-80"><SpecChart spec={GALLERY_PIE} /></div>
          </Row>
          <Row label="split bar">
            <div className="w-96"><SpecChart spec={GALLERY_BARS} /></div>
          </Row>
        </Section>

        <Section
          title="CountMeta"
          description="Standardized 'N units' metadata (words / segments / chars). Always thousands-separated + tabular-nums, auto-pluralized, middot-joined."
        >
          <Row label="single"><CountMeta items={[{ count: 1145, noun: 'word' }]} /></Row>
          <Row label="multiple">
            <CountMeta items={[{ count: 31, noun: 'segment' }, { count: 1145, noun: 'word' }]} />
          </Row>
          <Row label="singular"><CountMeta items={[{ count: 1, noun: 'segment' }]} /></Row>
          <Row label="chars"><CountMeta items={[{ count: 8420, noun: 'char' }]} /></Row>
        </Section>

        <Section
          title="DotSeparator"
          description="The inline middot (·) that separates adjacent metadata bits in list/meta rows (components/ui/dot-separator.tsx). One glyph + spacing in one place — CountMeta and the TM list row both use it. Color-neutral (inherits the parent's text color)."
        >
          <Row label="separator">
            <span className="text-sm text-gray-500 dark:text-gray-400 inline-flex items-center">
              <span className="font-mono">en → es, fr, de</span>
              <DotSeparator />Acme<DotSeparator />69 entries
            </span>
          </Row>
        </Section>

        <Section
          title="LanguageCode & LanguagePair"
          description="Consistent, background-free treatment for language codes (components/ui/language-code.tsx) — monospace, uppercase, so BCP-47 codes read the same everywhere. LanguagePair renders a source→targets arrow, and caps the list with an overflow chip when given `max`."
        >
          <Row label="code"><LanguageCode code="pt-BR" /></Row>
          <Row label="pair (single)"><LanguagePair source="en" targets="es" /></Row>
          <Row label="pair (multi)"><LanguagePair source="en" targets={['es', 'fr', 'de']} /></Row>
          <Row label="pair (capped)">
            <LanguagePair
              source="en"
              targets={['es', 'fr', 'de', 'it', 'pt-BR', 'nl', 'pl', 'ja']}
              max={5}
            />
          </Row>
        </Section>

        <Section
          title="ReorderIcon"
          description="The glyph inside DragHandle (components/ui/reorder-icon.tsx) — two bars flanked by up/down chevrons. On a sortable row use DragHandle, not the bare icon. Inherits text color; size via className."
        >
          <Row label="grip">
            <span className="text-gray-400 dark:text-gray-500"><ReorderIcon /></span>
            <span className="text-gray-700 dark:text-gray-300"><ReorderIcon className="size-5" /></span>
          </Row>
        </Section>

        <Section
          title="DragHandle"
          description="The grip on a sortable row (components/ui/drag-handle.tsx): a ghost icon-xs Button holding ReorderIcon, cursor-grab, muted until hovered — same focus ring and hover box as every other icon button. dnd-kit rows pass ref + attributes + listeners; HTML5-drag rows pass their mouse handlers. Used by the TM rows table, assignment rows, workflow steps and the sidebar customizer; a dnd-kit list wraps its rows in SortableList / SortableGridRow."
        >
          <Row label="default">
            <DragHandle />
          </Row>
          <Row label="custom title">
            <DragHandle tooltip="Drag to reorder (top = checked first)" />
          </Row>
        </Section>

        <Section
          title="SortableList & SortableGridRow"
          description="Drag-to-sort for a vertical list (components/list, dnd-kit). SortableList takes the ids in order and reports a drop as onMove(from, to); it renders no DOM, starts a pointer drag after 4 px, sorts from the keyboard with Space and arrows, and keeps rows inside the list's parent. Each SortableGridRow is one CSS grid row: it owns the slide transform and the dragged-row placeholder (tinted, outlined, data-dragging), and its children render the DragHandle with handleRef + handleProps, so only the grip starts a drag. Used by the TM rows table, the segmentation rules, the editor sidebar settings and the workflow step editor."
        >
          <Row label="drag a grip">
            <SortableGridRowDemo />
          </Row>
        </Section>

        <Section title="WorkflowStepsEditor" description="The ordered step list as an editor (components/WorkflowStepsEditor.tsx, rows in workflow/WorkflowStepRow.tsx), controlled: steps in, the whole list back on every change. Each row picks a library step and a default assignee; on a project (deadlines) each step also gets its deadline column, column headings over the rows (WorkflowStepHeadings) and, with two or more target languages, a Runs for button (workflow/StepLanguagesPicker.tsx) that says which languages the step runs for and opens the choice in a popover; the globe opens the languages with a date of their own as lines under the row (StepOwnDateLines), on the row's columns (StepRowLine). A locked row — a project step jobs have reached — comes first, shows a lock that says why instead of a grip, cannot change its step or be removed, and keeps its assignee, deadline and languages editable; the rows after it sort among themselves and never move above it. Add step stops at 9. Used by the library workflow dialog and the project Workflow tab.">
          <Row label="project, step 1 locked">
            <div className="w-full max-w-4xl"><WorkflowStepsEditorDemo /></div>
          </Row>
        </Section>

        <Section title="StepScopeFields & StepScopeChip" description="A library step's scope (components/workflow/StepScopeFields.tsx), controlled: a table with one row per segment type and a checkbox per column. In scope (greyed out and empty on a human step) is what the step's AI run takes; Approve and Lock act on segments of that type when the step starts. The last type in scope cannot be cleared and says why on hover, as do the type names and column headers. Edited only in the step library dialog. StepScopeChip (StepScopeChip.tsx) is the read-only summary on a step library row, the full sentences in its tooltip; a human step with nothing approved or locked shows none.">
          <Row label="hybrid step">
            <StepScopeFieldsDemo stepType="hybrid" />
          </Row>
          <Row label="human step">
            <StepScopeFieldsDemo stepType="human" />
          </Row>
        </Section>

        <Section title="FormField" description="Label + control + error wrapper (components/ui/form-field.tsx). action puts a small control, usually a TextLink, at the right end of the label row: the Excel columns' Select all / Clear. description is a one-sentence hint under the control. hint explains a term on hover of the label, which gets a dotted underline.">
          <Row label="default">
            <div className="w-64">
              <FormField label="Project name" required>
                <Input placeholder="Acme localization" />
              </FormField>
            </div>
          </Row>
          <Row label="with description">
            <div className="w-64">
              <FormField label="Glossary name" description="Shown to linguists in the editor.">
                <Input placeholder="Product terms" />
              </FormField>
            </div>
          </Row>
          <Row label="with hint">
            <div className="w-64">
              <FormField label="Approved segments" hint="Approved and auto-approved segments of the types in scope.">
                <Input placeholder="Skip" />
              </FormField>
            </div>
          </Row>
          <Row label="with error">
            <div className="w-64">
              <FormField label="Email" error="Enter a valid email address">
                <Input placeholder="you@example.com" aria-invalid />
              </FormField>
            </div>
          </Row>
          <Row label="with action">
            <div className="w-64">
              <FormField label="Columns to translate" action={<TextLink onClick={() => {}}>Select all</TextLink>}>
                <Input placeholder="Whole sheet" />
              </FormField>
            </div>
          </Row>
          <Row label='labelVariant="caps"'>
            <div className="w-64">
              <FormField label="Not in dictionary" labelVariant="caps">
                <p className="text-[13px]">Die <span className="text-red-600 dark:text-red-400">Zahlnug</span> ist fällig.</p>
              </FormField>
            </div>
          </Row>
        </Section>

        <Section title="Switch" description="An on/off control that commits at once, with no save button (components/ui/switch.tsx): on, disabled, and loading on and off. loading puts a spinner in the thumb and takes no clicks while the change is saved, keeping the full colour so the new position reads as the one asked for. Used where the change is the action: an MT engine on or off, Send feature use on the Integration Store page.">
          <SwitchDemo />
        </Section>

        <Section title="CheckboxField" description="Labeled checkbox row (components/ui/checkbox-field.tsx): a native checkbox + title + optional description, the whole strip clickable. Hover feedback is a subtle full-row background tint (hover:bg-accent) — the accent color is reserved for the checked state, not hover. The checkbox is vertically centered against the text. size=&quot;legal&quot; is a sentence to agree to: small, regular and over several lines (PapersConsent). Used by the Settings + org notification lists.">
          <CheckboxFieldDemo />
        </Section>

        <Section title="PapersConsent" description="The one tick on the papers an organization accepts (components/store-terms/PapersConsent.tsx): a legal-size CheckboxField whose label links each paper in a new tab. On a server we host and share, the Store's list; on any other, the Store Terms alone (shown here). Asked when the organization is made (setup, sign-up), or on the held page after sign-in.">
          <PapersConsentDemo />
        </Section>

        <Section title="CheckboxList" description="A labeled, scrollable list of CheckboxField rows with Select all / Clear in the label row (components/ui/checkbox-list.tsx), controlled by a Set of keys. placeholder replaces the list while it has no items. Used by New analysis (jobs) and Save to TM on a file (target languages).">
          <CheckboxListDemo />
        </Section>

        <Section title="PageHeader" description="Page title + optional subtitle + actions (components/layout/PageHeader.tsx).">
          <div className="rounded-lg border border-gray-200 dark:border-gray-800 p-4">
            <PageHeader
              title="Projects"
              subtitle="en → es, fr, de"
              actions={<CreateButton>New project</CreateButton>}
            />
          </div>
        </Section>

        <Section title="Wordmark" description="The OpenLoc wordmark in the display face (components/layout/Wordmark.tsx). Text only: wrap it in the link or heading the spot needs. `default` for the nav rail and the docs bar, `large` for the sign-in card, `hero` for the About page.">
          <div className="flex items-baseline gap-8">
            <Wordmark />
            <Wordmark size="large" />
            <Wordmark size="hero" />
          </div>
        </Section>

        <Section title="Alert" description="The inline bordered box for a warning or an error inside a page, dialog or form (components/ui/alert.tsx): auth errors, LoadFailed, the save-conflict banner, the one-time token reveal. tone='warning' is yellow with role='status', tone='error' is red with role='alert'; a blocking warning may pass role='alert'. Colours come from the chip palette (chipSurfaceClass / chipTextClass). Optional icon and bold title; className is layout only. Not for a full-width strip (SessionBanner), a one-line field error, or async feedback (toast).">
          <div className="space-y-3 max-w-xl">
            <Alert tone="warning" icon={<TriangleAlert />}>
              <strong>3</strong> segments are not yet confirmed. They will remain in their current state.
            </Alert>
            <Alert tone="warning" title="Copy your access key now — it won't be shown again.">
              <code className="block rounded border border-border bg-background px-3 py-2 text-xs text-foreground">olk_live_0123456789abcdef</code>
            </Alert>
            <Alert tone="error">Invalid email or password.</Alert>
            <Alert tone="error">
              <div className="flex flex-wrap items-center gap-3">
                <span>Couldn't load the projects: server unavailable</span>
                <Button size="sm" variant="outline" className="ml-auto">Retry</Button>
              </div>
            </Alert>
          </div>
        </Section>
        <Section title="Progress" description="Determinate progress bar (components/ui/progress.tsx) — spell check run, TM / termbase upload and import banners, the CAT editor's approved bar. value is a percent (clamped 0–100); null is indeterminate (full pulsing bar, for server-side work with no known end). size sm (h-1.5) sits inside a banner or toolbar, default (h-2) in a dialog. No tone: muted track, primary fill. tone takes a chip colour (track from chipSurfaceClass, fill from chipDotClass) when the bar carries a state: blue for an upload in progress, green for done. Not for a share-of-total chart (the Processing time dialog's stage bars). Always name it with aria-label or aria-labelledby.">
          <Row label="default">
            <div className="w-64"><Progress value={40} aria-label="Spell check progress" /></div>
          </Row>
          <Row label="sm · tone blue">
            <div className="w-64"><Progress value={65} size="sm" tone="blue" aria-label="Upload progress" /></div>
          </Row>
          <Row label="sm · tone green">
            <div className="w-64"><Progress value={82} size="sm" tone="green" aria-label="Segments approved" /></div>
          </Row>
          <Row label="indeterminate">
            <div className="w-64"><Progress value={null} size="sm" tone="blue" aria-label="Import progress" /></div>
          </Row>
        </Section>
        <Section title="AuthCard" description="A sign-in card (components/auth/AuthCard.tsx): its own heading, a muted line, then the body. AuthScreen centres it on the page colour, for the pages outside the app's shell. The email-change confirm page uses both; HostedAuthScreen (components/auth/HostedAuthScreen.tsx) adds the wordmark and the hosting region around the card on the sign-in and organization pages (hosting={false} leaves the hosting line and the regions out, on the Portal's sign-in page), and SignedInAs (components/auth/SignedInAs.tsx) says who is signed in there. width wide makes the card 416px, for a card with a list to read (Try OpenLoc free and easy). With an icon (iconTone grey or amber) it is a centered notice: the create organization page's &quot;Ask an admin to invite you&quot;.">
          <AuthCard title="Confirm your new sign-in email" subtitle="A muted line under the heading.">
            <div className="space-y-4">
              <Button type="button" variant="outline" className="w-full">Continue with a provider</Button>
              {/* OrDivider (components/auth/OrDivider.tsx): between the provider buttons and the email form. */}
              <OrDivider />
              <Button type="button" className="w-full">Confirm new email</Button>
            </div>
          </AuthCard>
          <AuthCard width="wide" title="Try OpenLoc free and easy" subtitle="A muted line under the heading.">
            <p className="text-sm">The body.</p>
          </AuthCard>
          <AuthCard icon={<Mail />} title="Ask an admin to invite you" subtitle="A muted line under the heading.">
            <p className="text-sm">The body, centered.</p>
          </AuthCard>
          {/* AuthLoadCard (components/auth/AuthLoadCard.tsx): the same pages while they load, and when that failed. */}
          <AuthLoadCard />
          <AuthLoadCard failed={{ what: 'organizations', query: { error: new Error('The server did not answer.'), refetch: () => {} } }} />
        </Section>

        <Section title="SettingsCard" description="One section of a settings page (components/layout/SettingsCard.tsx), always open: a slim header with icon, title, a live one-line summary and action buttons; then an optional toolbar strip (search, filters, a mode switch), the description and the body. flush lets a table run wall to wall. #id in the URL scrolls to it. Used by personal Settings and the Organization pages.">
          <SettingsCard title="Notification rules" id="debug-settings-plain" icon={<Bell />} summary="3 of 4 emails on · Task assignment, Step rejection, Deadline approaching" description="Master switches for email notifications.">
            <p className="text-sm">Card body</p>
          </SettingsCard>
          <SettingsCard title="New translation" id="debug-settings-headerless" hideHeader>
            <p className="text-sm">hideHeader: no header row when the page's own heading names the section (the Portal page's form); the title stays for screen readers.</p>
          </SettingsCard>
          <SettingsCard
            title="Members"
            id="debug-settings-toolbar"
            summary="59 members · 2 owners, 4 admins"
            toolbar={<Input placeholder="Search name or email..." className="max-w-xs text-sm" />}
            action={<Button size="xs">Invite</Button>}
          >
            <p className="text-sm">With a toolbar strip and a header action.</p>
          </SettingsCard>
        </Section>
        <Section title="EditorSidebarSection" description="One collapsible section of the CAT editor's Resources sidebar (components/EditorSidebarSection.tsx): a full-width DisclosureToggle header with a muted count or note on the right (meta; 0 shows nothing), an optional header action outside the toggle, and a body that unmounts while closed. Every sidebar section (TM matches, Internal matches, MT suggestion, Terminology, References, Context, History, QA findings, Comments) uses it.">
          <div className="w-72 rounded-md border border-border bg-card">
            <EditorSidebarSection title="TM matches" open onToggle={() => {}} meta="2" data-testid="debug-sidebar-section-open">
              <p className="text-xs text-muted-foreground">Section body</p>
            </EditorSidebarSection>
            <EditorSidebarSection title="History" open={false} onToggle={() => {}} meta="5" data-testid="debug-sidebar-section-closed">
              <p className="text-xs">Hidden while closed</p>
            </EditorSidebarSection>
          </div>
        </Section>
        <Section title="QueryBoundary" description="The body of a card that owns one query (components/layout/QueryBoundary.tsx): children(data) once the data is there, a small LoadingPlaceholder while the first fetch runs, LoadFailed with Retry when it failed. Loaded data stays when a background refetch fails. Pass the useQuery result and what names the thing in the error. Used by the Organization settings cards.">
          <div className="space-y-3">
            <QueryBoundary query={{ data: ['en → de', 'en → fr'], isPending: false, error: null, refetch: () => {} }} what="language pairs">
              {pairs => <p className="text-sm">{pairs.join(', ')}</p>}
            </QueryBoundary>
            <QueryBoundary query={{ data: undefined, isPending: false, error: new Error('server unavailable'), refetch: () => {} }} what="language pairs">
              {() => null}
            </QueryBoundary>
          </div>
        </Section>
        <Section title="EmptyState" description="Neutral placeholder for empty lists (components/layout/EmptyState.tsx). size=&quot;panel&quot; is the one-line form for the editor's Resources sections, with an optional action link.">
          <div className="rounded-lg border border-gray-200 dark:border-gray-800">
            <EmptyState message="No projects yet. Create one to get started." />
          </div>
          <div className="mt-2 w-64 rounded-lg border border-gray-200 dark:border-gray-800 py-1">
            <EmptyState size="panel" message="The project has no TM." action={<TextLink to="/projects">Set up</TextLink>} />
          </div>
        </Section>

        <Section title="CatalogueRow" description="One integration in a list (components/extensions/CatalogueRow.tsx): its tile (brand mark or initial), name with type chips, an optional second line of chips (where it comes from, its status), an optional muted line, then a fixed action column so rows line up. Inside CatalogueList. With `to`, the name is a link and the whole row opens that page. The Integrations list uses it: the action is an Added chip or an outline Add.">
          <CatalogueList>
            <CatalogueRow id="github" name="GitHub" to="/debug" testId="debug-catalogue-row" chips={<Chip>Content connector</Chip>} subChips={<><ExtensionTierChip tier="sideloaded" /><Chip color="green">3 repos</Chip></>}
              action={<Chip color="green" icon={<Check />}>Added</Chip>} />
            <CatalogueRow id="acme-qe" name="Acme QE" to="/debug" testId="debug-catalogue-row" chips={<><Chip>QE</Chip><Chip>APE</Chip></>}
              summary="Scores translations. By Example Ltd · Free"
              action={<Button variant="outline" size="sm" startIcon={<Plus />}>Add</Button>} />
            <CatalogueRow id="deepl" name="DeepL" testId="debug-catalogue-row" chips={<Chip>MT</Chip>}
              subChips={<Chip color="green">1 key</Chip>} action={<Chip color="green" icon={<Check />}>Added</Chip>} />
          </CatalogueList>
        </Section>

        <Section title="VerticalDivider" description="Thin vertical rule between groups of controls in one row (components/ui/vertical-divider.tsx) — the CAT editor filter groups, the advanced search toggles, the QA severity picker. Decorative (aria-hidden); pass className for height or colour.">
          <Row label="between groups">
            <div className="flex items-center gap-2 text-xs">
              <Chip>Draft (0)</Chip><Chip>Approved (3)</Chip>
              <VerticalDivider />
              <Chip>TM</Chip><Chip>MT</Chip>
              <VerticalDivider />
              <Chip>Commented</Chip>
            </div>
          </Row>
        </Section>

        <Section title="WorkflowStepChips" description="A workflow's steps as a stepper (components/workflow/WorkflowStepChips.tsx): numbered dots on a rail, the type icon beside the name, the AI router as a TextLink to the AI page, then who picks the step up or Automated. `pretranslation` heads the rail with the unnumbered Pre-translation row — it happens before any step, so steps count from 1; never a step 0. Under Workflow it shows only while MT on upload has a router; under Raw MT/AI (New project, template) it is the whole rail. `selection` makes each step a radio for a dialog that asks which step (Reject's target); `blockReason` greys out a step and says why on hover; `trailing` here carries each step's state.">
          <SelectableStepsDemo />
          <WorkflowStepChips
            steps={[
              { name: 'Auto APE', step_type: 'ai', step_definition_id: 1, ai_router_id: 1, ai_router_name: 'Default QE+APE router' },
              { name: 'Review', step_type: 'human', step_definition_id: 2 },
            ]}
            pretranslation={<MTRouterLink mtRouterName="Default MT router" onPickRouter={() => toast('Would scroll to the MT router')} />}
          />
        </Section>

        <Section title="Breadcrumbs" description="Navigation trail above page titles (components/layout/Breadcrumbs.tsx). Each item is a label + optional link; the last is the current page (aria-current). Slash-separated. `trailing` puts chips after the current crumb — the CAT editor's target language, current step and step deadline. `actions` puts page controls at the right end of the same line.">
          <div className="space-y-3 rounded-lg border border-gray-200 dark:border-gray-800 p-4">
            <Breadcrumbs items={[
              { label: 'Projects', to: '/projects' },
              { label: 'Acme localization', to: '/projects/1' },
              { label: 'Settings' },
            ]} />
            <Breadcrumbs
              items={[
                { label: 'Projects', to: '/projects' },
                { label: 'Acme localization', to: '/projects/1' },
                { label: 'guide.docx' },
              ]}
              trailing={<><Chip color="blue">Translation</Chip><Chip>DE</Chip></>}
              actions={<Button variant="outline" size="sm">Download</Button>}
            />
          </div>
        </Section>

        <Section title="ColumnResizeHandle" description="The drag strip centred on a column header's right edge, over its border (components/ui/column-resize-handle.tsx). The header cell must be positioned (relative or sticky); the caller wires the drag and the double-click reset. The default variant, hover, shows only on hover, for tables whose column borders already show where to drag (the project Tasks tab, the CAT editor's segment table); variant grip adds a grip on the edge for a table without them (the analysis breakdown's File column).">
          <Row label="header">
            <div className="flex w-96 rounded border border-gray-200 text-xs font-medium uppercase text-gray-500 dark:border-gray-800">
              <div className="relative flex-1 border-r border-gray-200 px-3 py-2 dark:border-gray-800">Source<ColumnResizeHandle /></div>
              <div className="relative flex-1 border-r border-gray-200 px-3 py-2 dark:border-gray-800">Translation<ColumnResizeHandle active /></div>
              <div className="flex-1 px-3 py-2">Match</div>
            </div>
          </Row>
          <Row label="variant grip (no column borders)">
            <div className="flex w-96 rounded border border-gray-200 text-xs font-medium uppercase text-gray-500 dark:border-gray-800">
              <div className="relative w-40 border-r border-gray-200 px-3 py-2 dark:border-gray-800">File<ColumnResizeHandle variant="grip" /></div>
              <div className="flex-1 px-3 py-2 text-right">New</div>
            </div>
          </Row>
        </Section>

        <Section title="PanelResizeHandle" description="The in-flow drag strip between a pane and a panel sized by usePanelResize (components/ui/panel-resize-handle.tsx): a thin line that lights up on hover, focus and while dragging. It follows the hook's edge — vertical beside a side panel (the CAT editor's Resources panel), horizontal above a bottom panel (the CAT editor's document preview, edge: 'top'). Arrow keys resize; double-click resets.">
          <Row label="side panel"><PanelResizeHandleDemo edge="left" /></Row>
          <Row label="bottom panel"><PanelResizeHandleDemo edge="top" /></Row>
        </Section>

        <Section title="PanelLauncher" description="The labelled tab a closed panel leaves where it was (components/ui/panel-launcher.tsx): click it to open the panel, or drag it to pull the panel out at the size you want (usePanelResize's reopenDragProps). edge left is a tab down the side of a right-hand panel (the CAT editor's Resources), edge top a bar under the content for a bottom panel (the CAT editor's Document preview).">
          <Row label="side panel"><div className="flex h-40"><PanelLauncher label="Resources" edge="left" resize={{ reopenDragProps: { onPointerDown: () => {} }, isResizing: false }} onClick={() => {}} tooltip="Open the panel" /></div></Row>
          <Row label="bottom panel"><div className="w-96"><PanelLauncher label="Document preview" edge="top" resize={{ reopenDragProps: { onPointerDown: () => {} }, isResizing: false }} onClick={() => {}} tooltip="Open the panel" className="w-full" /></div></Row>
        </Section>

        <Section title="ConfirmDialog" description="Destructive/positive confirmation modal (components/ConfirmDialog.tsx, base-ui AlertDialog). Cancels on outside-click.">
          <Row label="confirm"><ConfirmDialogDemo /></Row>
          <Row label="secondaryAction"><ConfirmDialogDemo withSecondary /></Row>
        </Section>

        <Section title="Dialog" description="The base modal (components/ui/dialog.tsx) behind the create/edit dialogs (TM, customer, analysis…). Used controlled — open + onOpenChange. Header / body / footer + auto close button. size=&quot;full&quot; fills the window, for a table opened with ExpandButton.">
          <Row label="dialog"><DialogDemo /></Row>
        </Section>

        <Section title="DataTable" description="Sortable table (components/ui/data-table.tsx, TanStack Table) behind Terminology / TM / Analyses. Pass columns + data; cells can render any component (status pill below). A column with meta.sort ({ direction, rank?, hint?, arrow?, onToggle(shift) }) gets a sort button in its header: a faint arrow when direction is null, else the direction's arrow (arrow overrides it: down for a column's natural order), a rank badge from 2 levels up, and a hint tooltip. aria-sort goes on rank 1 only. The caller sorts the data (on the server when the list loads in pages, up to 3 levels with Shift+click). onRowClick gets the click event too, and onRowAuxClick (opt-in) a middle click outside the row's links and controls, so openRowLink (lib/row-link.ts) opens the row's page in a new tab on Cmd/Ctrl+click or a middle click. VirtualDataTable is the virtualized variant for large sets. groupBy ({ key, header, closed?, onToggle? }) puts one full-width row before each group of rows that share a key, and hides the rows of a closed group (the file configurations list).">
          <DataTable columns={DEMO_TABLE_COLUMNS} data={DEMO_TABLE_ROWS} />
          <DataTable columns={DEMO_SORTED_COLUMNS} data={DEMO_TABLE_ROWS} />
          <Row label="groupBy"><DataTable columns={DEMO_TABLE_COLUMNS} data={DEMO_TABLE_GROUPED_ROWS} groupBy={DEMO_TABLE_GROUP_BY} /></Row>
          <Row label="groupBy, groups that open and close"><DataTableOpenCloseGroupsDemo /></Row>
        </Section>

        <Section title="VirtualDataTable" description="Virtualized table for large sets (components/ui/virtual-data-table.tsx, TanStack Table + Virtual) — used by TM / Terminology browsers. Sticky header, only visible rows are in the DOM, optional infinite-scroll via onLoadMore. Needs a bounded-height scroll container; 60 rows shown in a fixed viewport. Grouped headers (a column with `columns`) span their group; meta.className styles a column&apos;s header and body cells (a sticky first column); scrollSideways keeps the minimum width on every screen, for a table wider than the window (an analysis&apos;s Expand view).">
          <div className="h-64 rounded-lg border border-gray-200 dark:border-gray-800">
            <VirtualDataTable columns={DEMO_TABLE_COLUMNS} data={DEMO_VIRTUAL_ROWS} />
          </div>
        </Section>

        <Section title="Tabs" description="Segmented tab control (components/ui/tabs.tsx), for panels within one route; variant=&quot;nav&quot; draws them like SubNav. A section whose panels each deserve their own URL uses SubNav instead — that is what the project, template and translation memory pages do.">
          <Tabs defaultValue="overview" className="max-w-md">
            <TabsList>
              <TabsTrigger value="overview">Overview</TabsTrigger>
              <TabsTrigger value="settings">Settings</TabsTrigger>
              <TabsTrigger value="activity">Activity</TabsTrigger>
            </TabsList>
            <TabsContent value="overview" className="pt-3 text-sm text-gray-500 dark:text-gray-400">Overview panel content.</TabsContent>
            <TabsContent value="settings" className="pt-3 text-sm text-gray-500 dark:text-gray-400">Settings panel content.</TabsContent>
            <TabsContent value="activity" className="pt-3 text-sm text-gray-500 dark:text-gray-400">Activity panel content.</TabsContent>
          </Tabs>
          <Row label='variant="nav" (looks like SubNav; the Portal page)'>
            <Tabs defaultValue="files" className="max-w-md">
              <TabsList variant="nav">
                <TabsTrigger value="files">Files or text</TabsTrigger>
                <TabsTrigger value="ai">From AI chat</TabsTrigger>
                <TabsTrigger value="api">API</TabsTrigger>
              </TabsList>
            </Tabs>
          </Row>
        </Section>

        <Section title="StepSlider" description="A pill slider over a few named stops (components/ui/step-slider.tsx): a dot per stop, the labels underneath and an optional caption above that follows the value. Keyboard: arrows, Home and End. Used by the prompt's Document context (0 / 1 / 2 / 5 / 10 / Max).">
          <StepSliderDemo />
        </Section>

        <Section title="RangeSlider" description="Two thumbs that pick a from–to range of whole numbers (components/ui/range-slider.tsx); the thumbs may meet for a range of one value. The caller shows the value beside it and may paint the part between the thumbs. Keyboard: arrows by one, Page Up / Page Down by ten, Home and End. Used by a TM match task's range in the View dialog.">
          <RangeSliderDemo />
        </Section>

        <Section title="RadioOption" description="One row of a vertical radio list (components/ui/radio-option.tsx): radio, label and a hint line, the checked row outlined in the primary colour, a disabled row faded. For options that need a sentence each, such as the spell check scope and the setup page's sign-in method; a few words each is a ChoiceToggle.">
          <Row label="with a disabled option"><RadioOptionDemo /></Row>
        </Section>
        <Section title="ChoiceToggle" description="Segmented single choice (components/ui/choice-toggle.tsx): a few options in one pill, one checked. Radio semantics — it answers &quot;which of these?&quot; — unlike Tabs, which switch panels. Used by the chart builder's chart type and the new dashboard's visibility. size=&quot;sm&quot; fits a row of small controls: Search in, in the search options and the TM find &amp; replace popup. fill stretches it to a fixed-width column and shares the width among the options, as in a segmentation rule's Break / No break.">
          <Row label="with icons"><ChoiceToggleDemo /></Row>
          <Row label="small"><ChoiceToggleSmallDemo /></Row>
          <Row label="primary tone + caption (heads a card)"><ChoiceTogglePrimaryDemo /></Row>
          <Row label="small, fill (168px column)"><ChoiceToggleFillDemo /></Row>
        </Section>

        <Section title="Toast" description="Transient notifications via sonner (the toast() helper). Success / error / info — used app-wide after mutations.">
          <Row label="toasts">
            <Button variant="outline" onClick={() => toast.success('Saved successfully')}>Success</Button>
            <Button variant="outline" onClick={() => toast.error('Something went wrong')}>Error</Button>
            <Button variant="outline" onClick={() => toast('Heads up', { description: 'A neutral, informational message.' })}>Info</Button>
          </Row>
        </Section>

        <Section title="SaveStatus" description="The inline state of a change that saves on its own (components/ui/save-status.tsx): Saving... while the request runs, then Saved ✓ for five seconds (useSavedFlash), then nothing. Used by the TM and assignment rows. A form with a Save button uses the button's loading state instead.">
          <Row label="saving"><SaveStatus saving saved={false} /></Row>
          <Row label="saved"><SaveStatus saving={false} saved /></Row>
          <Row label="live"><SaveStatusDemo /></Row>
        </Section>

        <Section title="LoadingPlaceholder" description="Delayed loading indicator (components/layout). Appears after 1s so fast loads don't flash; shown immediately here with delayMs={0}.">
          <div className="rounded-lg border border-gray-200 dark:border-gray-800">
            <LoadingPlaceholder delayMs={0} />
          </div>
        </Section>

        <Section title="SafeHTML" description="Sanitized HTML render (components/SafeHTML.tsx, DOMPurify) — the mandated replacement for dangerouslySetInnerHTML. Allows only TMS formatting tags (strong/em/sup/sub/span/p/br) + class/data-* attrs; everything else is stripped. Below: the same string with a <script> and an onclick — both gone.">
          <Row label="formatting">
            <SafeHTML html="Ship <strong>before</strong> the <em>deadline</em>: H<sub>2</sub>O, x<sup>2</sup>." className="text-sm text-gray-700 dark:text-gray-300" />
          </Row>
          <Row label="stripped">
            <SafeHTML html={'Safe <strong>bold</strong> <script>alert(1)</script><span onclick="evil()">no handlers</span>'} className="text-sm text-gray-700 dark:text-gray-300" />
          </Row>
        </Section>

        <Section title="SessionBanner" description="The strip above the header while the session is not the user's own org (components/layout/SessionBanner.tsx): an operator viewing an org, or a visit to the shared demo organization. It also carries the instance admin's notice that the server's Store access needs a look (StoreAccessBanner), the notice that the assistant has no key (AssistantKeyBanner), and, for owners and admins, a newer version of a paper the organization accepted, with Accept (StoreTermsBanner), and a browser that is not at the server's own address (ServerAddressBanner). Every banner is mounted in AppFrame's banners (AppBanners, PortalBanners), so it spans the window. An optional icon goes before the text. The action is a link or a link-styled button. tone='blue' is a guide the user follows in their own org: the Start strip (GetStartedStrip).">
          <div className="space-y-2">
            <SessionBanner action={<SessionBannerAction href="#">Exit</SessionBannerAction>}>
              You&rsquo;re viewing <strong>Acme Localization</strong> as a platform operator.
            </SessionBanner>
            <SessionBanner action={<SessionBannerAction onClick={() => {}}>Back to Acme Localization</SessionBannerAction>}>
              You&rsquo;re in the <strong>Playground</strong>: sample data, look around freely. Changes won&rsquo;t be saved.
            </SessionBanner>
            <SessionBanner icon={ScrollText} action={<SessionBannerAction onClick={() => {}}>Accept</SessionBannerAction>}>
              A new version of the <TextLink href="#" tone="inherit" underlined>OpenLoc Integration Store Terms</TextLink> is in force. Accept it for your organization.
            </SessionBanner>
            <SessionBanner icon={Server} action={<SessionBannerAction href="#" newTab>Fix BASE_URL</SessionBannerAction>}>
              <strong>This server&rsquo;s address is set to http://localhost:8080, but you opened it at http://203.0.113.10:8080.</strong> Email links, the Store connection and some other things may not work.
            </SessionBanner>
            <SessionBanner action={<SessionBannerAction href="#">OpenLoc Integration Store</SessionBannerAction>}>
              Trial, 5 days left. Talk to us for a license.
            </SessionBanner>
            <SessionBanner tone="blue" icon={Rocket} action={<SessionBannerAction onClick={() => {}}>Start</SessionBannerAction>}>
              Want to start using OpenLoc for real? Your next step: connect to the Store
            </SessionBanner>
          </div>
        </Section>

        <Section title="ConflictBanner" description="The optimistic-lock (409) conflict banner (components/ConflictBanner.tsx) — side-by-side, shown by the CAT segment editor and the TM cell editor. Both versions stay visible; the user picks one explicitly (no dismiss trap). Heading copy branches on who edited (same user / named user / unknown).">
          <ConflictBannerDemo />
        </Section>

        <Section title="TaskControls" description="The CAT editor's current task (components/TaskControls.tsx), by its mode (lib/current-task.ts). TaskStepChip colours the step by the mode, and TaskDeadlineChip follows it while the task is in progress; both sit in the breadcrumb's trailing slot. TaskActions goes in the breadcrumb's actions slot: in progress shows Reject and Complete; a completed task tells a manager that an edit reopens it and reads as read-only for everyone else; an errored task offers Re-run and Complete; nothing started reads Not started. TaskNotes is the row under the toolbar: the job's error while the task is errored, with Skip AI step when a hybrid step's AI run failed, the last attempt's error while a run waits for its retry (the automation_running row), and why a later step sent the job back. TaskNoteChips go beside the toolbar buttons while the task is in progress: the comment the previous step left (it opens by itself the first time) and the last AI run, each a chip that opens a popover (the editable row).">
          <TaskControlsDemo />
        </Section>

        <Section title="AddItemButton" description="The standard 'add a row' affordance (components/list/AddItemButton.tsx) — a slim, full-width dashed '+ New …' button sized to match a list row, so it slots in place of the first item or the empty state.">
          <div className="max-w-md space-y-2">
            <AddItemButton label="New provider" onClick={() => {}} />
            <AddItemButton label="New provider" onClick={() => {}} disabled title="Finish the last one first" />
          </div>
        </Section>

        <Section title="EditPanel" description="A shared edit/new form shell (components/ui/edit-panel.tsx): inline editable name (InlineNameField) on the left, Save / Delete / Cancel(✕) on the right, a wall-to-wall divider, then the form's fields below. Esc cancels. Wrap any 'edit or create one entity' form so the UX is identical everywhere.">
          <div className="max-w-xl">
            <EditPanelDemo />
          </div>
        </Section>

        <Section title="DisclosureToggle" description="The inline show/hide control (components/ui/disclosure-toggle.tsx): a chevron that turns when open, aria-expanded and aria-controls. default for small sentence-case text, caps for the 11px section labels inside AI cards, field for a whole form field that starts collapsed, row for the name of a list or table row that opens in place (the Analyses tab's accordion rows). The trailing chevron puts it at the right end of a full-width toggle (the Start page's steps). Page-level sections use SlimCollapsibleSection instead.">
          <DisclosureToggleDemo />
        </Section>

        <Section title="SlimCollapsibleSection & SectionInfo" description="The titled collapsible section (components/layout/SlimCollapsibleSection.tsx) — header toggles the body; chip / info / action sit outside the toggle; title leftmost, chevron trailing right. No card: a hairline under the header gives the row a floor without boxing the section in, plus a light hover fill and a focus-visible ring (the header is tabbable). Open state lives in the useCollapsibleOpen hook and is not persisted across mounts, unless the page passes open + onOpenChange to drive its sections together (the file configurations list's Expand all / Collapse all). The compact size is the slim form for a list of sections, like the Tasks tab's workflow steps (14px title, 6px padding); toggleLabel puts 'Show 3 tasks' / 'Hide 3 tasks' by the chevron, disabled makes a muted row that does not open, variant='grouped' sections, side by side in one parent, stack as cards — closed rows touch as one card, an open one is a card of its own, its body inside, with a gap above and below — and tone colours the header with a chip surface (the Tasks tab: green for a finished step, yellow for one in progress). SectionInfo (components/ui/section-info.tsx) is the little info-icon tooltip next to a title; its amber tone is the warning form, its red tone the error form, the icon prop swaps the tone's icon (the Tasks tab's step rows: Sent back, AI step running, Comment), and its small size sits beside small text.">
          <SlimCollapsibleSection
            title="Providers"
            defaultOpen
            info={<SectionInfo label="About providers">Reusable model configs — define once, reference from any AI engine row.</SectionInfo>}
            chip={<Badge variant="outline" className="uppercase tracking-wide">Advanced</Badge>}
            action={<CreateButton>New provider</CreateButton>}
          >
            <div className={listRowClass}>
              <span className="font-medium">A list row</span>
              <span className="text-xs text-muted-foreground">listRowClass — 40px, shared with AddItemButton</span>
            </div>
            <div className={listCardClass}>
              <div className="font-medium">A list card</div>
              <div className="text-sm text-gray-500 mt-1">listCardClass — one card per item (Projects, Tasks, Translation memories, Terminology, Templates)</div>
            </div>
          </SlimCollapsibleSection>
          <div>
            <SlimCollapsibleSection title="Translation" size="compact" toggleLabel="3 tasks" variant="grouped">
              {null}
            </SlimCollapsibleSection>
            {/* Open in the middle: a card of its own, with the gap above and below. */}
            <SlimCollapsibleSection title="Review" size="compact" toggleLabel="2 tasks" variant="grouped" tone="yellow" defaultOpen>
              <div className={listRowClass}>
                <span className="font-medium">A compact section: one in a list of many</span>
              </div>
            </SlimCollapsibleSection>
            <SlimCollapsibleSection title="Sign-off" size="compact" toggleLabel="No tasks" variant="grouped" tone="green" disabled>
              {null}
            </SlimCollapsibleSection>
          </div>
          <Row label="controlled: open + onOpenChange"><ControlledSectionsDemo /></Row>
          <Row label="SectionInfo tone / size">
            <SectionInfo label="Info">Muted, the default.</SectionInfo>
            <SectionInfo tone="amber" label="Warning">Amber, for a note that must not be overlooked.</SectionInfo>
            <SectionInfo tone="red" label="Error">Red, for an error: the message goes here.</SectionInfo>
            <SectionInfo icon={Undo2} label="Sent back">The icon prop swaps the tone's icon for a note of another kind.</SectionInfo>
            <SectionInfo size="sm" label="Small info">Beside small text.</SectionInfo>
            <SectionInfo tone="amber" size="sm" label="Small warning">Small and amber.</SectionInfo>
          </Row>
        </Section>

        <Section title="LinkTile" description="A large link (components/ui/link-tile.tsx): an icon, a title and a line on what it opens, in a new tab. For a short row of big choices that leave the page, such as the AI apps and the API on the Portal page. to for an app page, href for one elsewhere; centered stacks it in the middle for a row of logos. LinkTileIcon is the square behind a lucide icon, tinted in the link colour or grey. size small is a short card with no icon, for a row of places to go (the hosting regions on the sign-in pages); current marks the one the person is on with a dark border and a check, and is not a link; newTab false opens the others in the same tab.">
          <Row label="centered, in a row / plain">
            <div className="grid w-full grid-cols-2 gap-3 sm:grid-cols-4">
              <LinkTile to="/mcp-settings" centered icon={<LinkTileIcon><Plus /></LinkTileIcon>} title="More AI apps" hint="Any app with MCP" />
              <LinkTile to="/api" icon={<LinkTileIcon tinted><KeyRound /></LinkTileIcon>} title="Create an access key" hint="Your scripts sign in with it." />
            </div>
          </Row>
          <Row label="small: current / other">
            <div className="flex flex-wrap gap-3">
              <LinkTile size="small" current title="EU" hint="European Union" />
              <LinkTile size="small" href="#" newTab={false} title="US" hint="United States" />
            </div>
          </Row>
        </Section>

        <Section title="ProviderTile" description="Provider tile (components/ai/ProviderTile.tsx): brand logo left, name right, in a rounded rectangle. ProviderTileRow is a 4-column grid, so exactly FOUR sit side by side at any container width and a fifth starts a second row of the same size. A fixed tile width could not promise that — w-60 fits the 1000px collapsible body but wrapped to three in this 976px gallery, which is why the tile is w-full and the grid owns the sizing. Optional meta line, optional onClick (adds hover + focus ring + aria-pressed). The optional `enabled` prop tints an on tile and fades a dashed off one; leave it undefined for a tile with no switch, so an ordinary tile is never mistaken for a disabled one.">
          <ProviderTileRow>
            <ProviderTile provider="ext:mockqe" name="Mock QE" />
            <ProviderTile provider="openai" name="OpenAI" />
            <ProviderTile provider="claude" name="Claude" />
            <ProviderTile provider="deepl" name="DeepL" />
          </ProviderTileRow>
          <ProviderTileRow>
            <ProviderTile provider="openai" name="OpenAI" meta="api.openai.com" />
            <ProviderTile provider="azure" name="Microsoft Azure" meta="acme.openai.azure.com" selected />
            <ProviderTile provider="claude" name="Claude" meta="2 keys" onClick={() => toast.success('Tile clicked')} />
            <ProviderTile provider="langdock" name="Langdock" meta="EU region" />
          </ProviderTileRow>
          <ProviderTileRow>
            <ProviderTile provider="openai" name="OpenAI" meta="Default endpoint" enabled />
            <ProviderTile provider="claude" name="Claude" meta="Disabled" enabled={false} />
            <ProviderTile provider="ext:mockqe" name="Mock QE" meta="No key yet" enabled />
            <ProviderTile provider="gemini" name="Google Gemini" meta="Not configured" enabled={false} />
          </ProviderTileRow>
        </Section>

        <Section title="ProviderModelChip" description="AI-domain summary chip (components/ai/ProviderModelChip.tsx): «provider icon» model | MODE. Model and mode each drop out with their separator when absent — an MT engine row is provider + icon alone. Shared by the prompt list and the AI-engine list so they stay visually identical. (Stays in ai/ — it's provider-specific.)">
          <Row label="llm"><ProviderModelChip provider="openai" model="gpt-4o" mode="MT" /></Row>
          <Row label="qe+ape"><ProviderModelChip provider="claude" model="claude-sonnet-4" mode="QE+APE" /></Row>
          <Row label="integration"><ProviderModelChip provider="ext:mockqe" name="Mock QE" mode="QE+APE" /></Row>
          <Row label="mt engine"><ProviderModelChip provider="deepl" /></Row>
        </Section>

        <Section title="PageContainer" description="The page wrapper template (components/layout/PageContainer.tsx). Every page picks a width so content never hugs the window edge or over-stretches. This gallery uses it too. Widths visualized (relative):">
          <div className="space-y-2">
            {([
              ['default', 'w-full', 'list / detail / forms — capped + centered'],
              ['full', 'w-full', 'editor / browser — full height, no cap'],
              ['docs', 'w-full', 'docs pages — full height, capped + centered, header lined up (docsBar)'],
            ] as const).map(([name, w, desc]) => (
              <div key={name} className="flex items-center gap-3">
                <span className="w-16 shrink-0 text-xs font-mono text-gray-400 dark:text-gray-500">{name}</span>
                <div className={`${w} h-6 rounded bg-primary/10 border border-primary/40`} />
                <span className="text-xs text-gray-500 dark:text-gray-400 shrink-0">{desc}</span>
              </div>
            ))}
          </div>
        </Section>
      </PageContainer>
    </TooltipProvider>
  )
}

function ChoiceToggleFillDemo() {
  const [value, setValue] = useState<'break' | 'no-break'>('break')
  return (
    <div className="w-[168px]">
      <ChoiceToggle
        size="sm"
        fill
        value={value}
        onChange={setValue}
        aria-label="Action"
        options={[
          { value: 'break', label: 'Break' },
          { value: 'no-break', label: 'No break' },
        ]}
      />
    </div>
  )
}

function PanelResizeHandleDemo({ edge }: { edge: 'left' | 'top' }) {
  const resize = usePanelResize({ storageKey: `debug-panel-${edge}`, min: 40, max: 200, fallback: 100, label: 'Resize demo panel', edge })
  const vertical = edge === 'top'
  return (
    <div className={cn('flex h-48 w-96 rounded border border-gray-200 dark:border-gray-800', vertical && 'flex-col')}>
      <div className="flex-1 min-w-0 min-h-0 p-2 text-xs text-muted-foreground">Main pane</div>
      <PanelResizeHandle resize={resize} />
      <div className="shrink-0 bg-muted p-2 text-xs" style={vertical ? { height: resize.width } : { width: resize.width }}>Panel</div>
    </div>
  )
}

function ChoiceToggleSmallDemo() {
  const [value, setValue] = useState<SearchScope>('both')
  return (
    <ChoiceToggle
      size="sm"
      value={value}
      onChange={setValue}
      aria-label="Search in"
      options={[
        { value: 'both', label: 'Both' },
        { value: 'source', label: 'Source' },
        { value: 'target', label: 'Target' },
      ]}
    />
  )
}

function ChoiceTogglePrimaryDemo() {
  const [value, setValue] = useState<'workflow' | 'raw_mt'>('workflow')
  return (
    <ChoiceToggle
      value={value}
      onChange={setValue}
      aria-label="Workflow mode"
      tone="primary"
      options={[
        { value: 'workflow', label: 'Workflow', caption: 'Human and AI steps', icon: Workflow },
        { value: 'raw_mt', label: 'Raw MT/AI', caption: 'Pre-translation', icon: Languages },
      ]}
    />
  )
}

function RadioOptionDemo() {
  const [value, setValue] = useState<'password' | 'google' | 'microsoft'>('password')
  return (
    <div className="w-80 space-y-2" role="radiogroup" aria-label="Sign-in method">
      <RadioOption name="demo-method" value="password" current={value} onChange={setValue} label="Password" hint="Sign in with your email and a password." />
      <RadioOption name="demo-method" value="google" current={value} onChange={setValue} label="Google" hint="You need an OAuth client in the Google Cloud console." />
      <RadioOption name="demo-method" value="microsoft" current={value} onChange={setValue} label="Microsoft" hint="This server cannot save sign-in keys." disabled />
    </div>
  )
}

function ChoiceToggleDemo() {
  const [value, setValue] = useState<'line' | 'bar' | 'pie'>('line')
  return (
    <ChoiceToggle
      value={value}
      onChange={setValue}
      aria-label="Chart type"
      options={[
        { value: 'line', label: 'Line', icon: LineChart },
        { value: 'bar', label: 'Bar', icon: BarChart3 },
        { value: 'pie', label: 'Pie', icon: PieChart },
      ]}
    />
  )
}

function IssueTextFieldDemo() {
  const [text, setText] = useState('')
  const [files, setFiles] = useState<File[]>([])
  return (
    <IssueTextField value={text} onChange={setText} files={files} onFilesChange={setFiles} rows={3}
      placeholder="Paste a screenshot here" filesTestId="debug-issue-text-files" className="max-w-lg" />
  )
}

function MentionTextFieldDemo() {
  const [text, setText] = useState('Please check @[user:1]')
  const people = [
    { kind: 'user' as const, id: 1, name: 'Lena Ling' },
    { kind: 'user' as const, id: 2, name: 'Olga Owner' },
    { kind: 'vendor' as const, id: 3, name: 'Vendor One' },
  ]
  return (
    <div className="max-w-sm space-y-1">
      <MentionTextField value={text} onChange={setText} people={people} placeholder="Add a comment..." data-testid="debug-mention-field" />
      <p className="text-xs text-muted-foreground" data-testid="debug-mention-value">{text}</p>
    </div>
  )
}

function AttachmentsFieldDemo() {
  const [files, setFiles] = useState<File[]>([])
  return (
    <AttachmentsField value={files} onAdd={added => setFiles(addAttachments(files, added))}
      onRemove={i => setFiles(files.filter((_, j) => j !== i))} testId="debug-attachments-field" />
  )
}
