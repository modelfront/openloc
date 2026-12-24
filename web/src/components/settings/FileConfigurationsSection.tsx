import { useId, useState } from 'react'
import { Scissors, SlidersHorizontal } from 'lucide-react'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import type { FilterProfile, SegmentationProfile } from '@/api'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { Combobox } from '@/components/ui/combobox'
import { DisclosureToggle } from '@/components/ui/disclosure-toggle'
import { HelpTip } from '@/components/ui/help-tip'
import { profileLabel } from '@/lib/segmentation'
import { PICKABLE_FILTER_FORMATS, FILTER_FORMAT_LABELS, filterFormatHint, type FilterFormat } from '@/lib/filter-formats'
import { defaultFilterProfile } from '@/hooks/useFilterProfiles'
import { OpenLinkButton } from '@/components/ui/open-link-button'
import { filterProfilePath, segmentationProfilePath } from '@/lib/asset-links'
import { Hint } from '@/components/ui/tooltip'
import { OtherFileTypesNote } from '@/components/filter-profiles/OtherFileTypesNote'

/** The filter profile pickers' data: every format's profiles, the stored
 *  picks (a format left out uses its Default) and where a pick goes; null is
 *  the format's Default. */
export interface FilterPicks {
  byFormat: Record<FilterFormat, FilterProfile[]>
  values: Partial<Record<FilterFormat, number>>
  error?: unknown
  onRetry?: () => void
  onChange: (format: FilterFormat, id: number | null) => void
}

/**
 * The File configurations card of the settings editor: the segmentation
 * profile that splits the files uploaded from now on, and, on a template, the
 * filter profile
 * each file format is read with.
 * `profiles` are the ones that suit the source language; a `value` outside
 * them is the stored profile, listed under `storedLabel` so the field still
 * names it. A failed list shows the error and a Retry instead of the field.
 */
export function FileConfigurationsSection({ profiles, defaultId, onDefault, value, storedLabel, missing, disabled, readOnly = false, error, onRetry, onChange, filters }: {
  profiles: SegmentationProfile[]
  defaultId: number | null
  onDefault: (id: number) => void
  value: number | null
  storedLabel?: string
  /** Why the field needs a pick, shown under it. */
  missing?: string
  disabled?: boolean
  /** Shows the profiles with no control and no link to their pages; the
   *  segmentation profile is named by `storedLabel`. */
  readOnly?: boolean
  error?: unknown
  onRetry?: () => void
  onChange: (id: number) => void
  /** The picker per file format: templates only. A project takes the
   *  template's or the organization's, and a file gets its own pick when it
   *  is uploaded. */
  filters?: FilterPicks
}) {
  // Opening the picker alone does not change how files are segmented.
  const [picking, setPicking] = useState(false)
  const custom = picking || !!missing || value !== defaultId
  const stored = value != null && !profiles.some(p => p.id === value)
  const options = [
    ...(stored ? [{ value: String(value), label: storedLabel ?? `Profile #${value}` }] : []),
    ...profiles.map(p => ({ value: String(p.id), label: profileLabel(p) })),
  ]
  return (
    <div className="bg-card rounded-lg border border-gray-200 dark:border-gray-800 p-4 space-y-4" data-testid="file-configurations-section">
      {error ? <LoadFailed what="segmentation profiles" error={error} onRetry={onRetry} /> : (
        <>
          {readOnly ? <h3 className="text-sm font-medium">Segmentation profile</h3> : (
            <ChoiceToggle
              tone="primary"
              aria-label="Segmentation"
              data-testid="segmentation-mode"
              value={custom ? 'custom' : 'default'}
              options={[
                { value: 'default', label: 'Default segmentation', icon: Scissors, disabled: disabled || defaultId == null },
                { value: 'custom', label: 'Custom segmentation', icon: SlidersHorizontal, disabled },
              ]}
              onChange={mode => {
                if (mode === 'custom') setPicking(true)
                else if (defaultId != null && custom) {
                  setPicking(false)
                  onDefault(defaultId)
                }
              }}
            />
          )}
          <div className="flex items-center gap-1">
            {custom || readOnly ? (
              <Combobox
                value={value != null ? String(value) : ''}
                onChange={v => {
                  if (!v || Number(v) === value) return
                  setPicking(false)
                  if (Number(v) === defaultId) onDefault(Number(v))
                  else onChange(Number(v))
                }}
                options={options}
                placeholder="Pick a profile"
                className="w-80 max-w-full"
                disabled={disabled || readOnly}
                aria-invalid={!!missing}
                data-testid="segmentation-profile-select"
              />
            ) : (
              <span className="text-xs text-muted-foreground" data-testid="segmentation-default-profile">
                {options.find(option => option.value === String(value))?.label}
              </span>
            )}
            {value != null && !readOnly && <OpenLinkButton to={segmentationProfilePath(value)} label="Open segmentation profile" data-testid="segmentation-profile-open" />}
          </div>
          {missing && <p className="text-xs text-destructive" role="alert" data-testid="segmentation-profile-missing">{missing}</p>}
        </>
      )}
      {filters && (
        <div className="grid grid-cols-[auto_1fr] items-center gap-x-3 gap-y-2">
          <FilterProfilePickers filters={filters} disabled={disabled} readOnly={readOnly} />
        </div>
      )}
    </div>
  )
}

/** One picker per file format, rows of the card's grid; each shows the
 *  format's Default until another profile is picked. The rows collapse behind
 *  the heading, closed at first: the list grows with every format, and the
 *  heading's summary says which formats have a pick. A note under the rows
 *  says the other supported file types need no configuration. */
function FilterProfilePickers({ filters, disabled, readOnly = false }: { filters: FilterPicks; disabled?: boolean; readOnly?: boolean }) {
  const [open, setOpen] = useState(false)
  const rowsId = useId()
  const picked = PICKABLE_FILTER_FORMATS.filter(format => {
    const id = filters.values[format]
    return id != null && id !== defaultFilterProfile(filters.byFormat[format])?.id
  })
  const summary = picked.length === 0 ? 'All Default' : `${picked.map(f => FILTER_FORMAT_LABELS[f]).join(', ')} picked`
  const help = <HelpTip text="Decide how each file format is read: for example whether strings contain HTML, or which Excel columns to translate. A change applies to files uploaded afterwards. A file can also get another configuration when it is uploaded. Set them up under File configurations → File import settings." />
  // A failed load has no rows and no picks to summarise: a plain heading, then the error.
  if (filters.error) {
    return (
      <>
        <span className="col-span-2 mt-2 flex items-center gap-1 text-sm font-medium text-gray-700 dark:text-gray-300" data-testid="filter-profiles-heading">
          File import settings
          {help}
        </span>
        <div className="col-span-2"><LoadFailed what="file configurations" error={filters.error} onRetry={filters.onRetry} /></div>
      </>
    )
  }
  const heading = (
    <span className="col-span-2 mt-2 flex items-center gap-1">
      <DisclosureToggle open={open} onToggle={() => setOpen(o => !o)} controls={rowsId} variant="field"
        className="text-sm" summary={<>{' '}— {summary}</>} data-testid="filter-profiles-toggle">
        File import settings
      </DisclosureToggle>
      {help}
    </span>
  )
  return (
    <>
      {heading}
      {open && (
        <div className="contents" id={rowsId} data-testid="filter-profile-pickers">
          {PICKABLE_FILTER_FORMATS.map(format => {
            const profiles = filters.byFormat[format]
            const fallback = defaultFilterProfile(profiles)
            const value = filters.values[format] ?? fallback?.id
            return (
              <FilterProfileRow key={format} format={format} profiles={profiles} value={value} defaultId={fallback?.id}
                readOnly={readOnly}
                disabled={disabled} onChange={id => filters.onChange(format, id === fallback?.id ? null : id)} />
            )
          })}
          <OtherFileTypesNote className="col-span-2 pl-3" />
        </div>
      )}
    </>
  )
}

function FilterProfileRow({ format, profiles, value, defaultId, disabled, readOnly, onChange }: {
  format: FilterFormat
  profiles: FilterProfile[]
  value: number | undefined
  defaultId: number | undefined
  disabled?: boolean
  readOnly?: boolean
  onChange: (id: number) => void
}) {
  // "(built-in)" as in the segmentation picker; the chip marks the org default.
  const options = profiles.map(p => ({ value: String(p.id), label: profileLabel(p), chip: p.org_default ? 'Org default' : undefined }))
  return (
    <>
      <Hint label={filterFormatHint(format)}><span className="pl-3 text-sm text-gray-700 dark:text-gray-300">{FILTER_FORMAT_LABELS[format]}</span></Hint>
      <div className="flex items-center gap-1">
        <Combobox
          value={value != null ? String(value) : ''}
          onChange={v => { if (v && Number(v) !== value) onChange(Number(v)) }}
          options={options}
          placeholder={defaultId == null && !readOnly ? 'Loading…' : 'Default'}
          className="w-80"
          disabled={disabled || readOnly}
          aria-label={`${FILTER_FORMAT_LABELS[format]} file configuration`}
          data-testid={`filter-profile-select-${format}`}
        />
        {value != null && !readOnly && (
          <OpenLinkButton to={filterProfilePath(value)} label={`Open ${FILTER_FORMAT_LABELS[format]} file configuration`}
            data-testid={`filter-profile-open-${format}`} />
        )}
      </div>
    </>
  )
}
