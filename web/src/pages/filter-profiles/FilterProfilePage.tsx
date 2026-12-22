// FilterProfilePage — one filter profile: its name, its format and the
// format's import options. A built-in is read-only (Duplicate makes an editable
// org profile); /file-configurations/filter-profiles/new creates one, from
// scratch or as a copy (?from=<id>, also set by the page's "Copy from" field),
// and the format is picked only there.
// Owners, admins and project managers edit; linguists never reach the page.

import { useMemo, useState } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Controller, useForm, useWatch } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { ApiError, createFilterProfile, getFilterProfile, getMe, updateFilterProfile, type FilterProfile } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { isManagerRole } from '../../lib/roles'
import { FILTER_FORMAT_EXTENSIONS, FILTER_FORMAT_LABELS, FILTER_FORMATS, filterFormatHint, isFilterFormat, type FilterFormat } from '../../lib/filter-formats'
import { addFileEnding, filterProfileSchema, hasXMLOptions, normalizeFileEnding, optionsOf, sortFilterProfiles, valuesOf, xmlDefaultValues, type FilterProfileForm } from '../../lib/filter-options'
import { profileLabel } from '../../lib/segmentation'
import { useFilterProfiles } from '../../hooks/useFilterProfiles'
import { useMutationWithToast } from '../../hooks/use-mutation-with-toast'
import { useScrollToError } from '../../hooks/useScrollToError'
import { useOnChange } from '../../hooks/useOnChange'
import { serverFieldError } from '../../lib/server-field-error'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { PageContainer } from '@/components/layout/PageContainer'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { EditableTitle } from '@/components/list/EditableTitle'
import { Alert } from '@/components/ui/alert'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { DuplicateButton } from '@/components/ui/duplicate-button'
import { Chip } from '@/components/ui/chip'
import { Combobox, MultiCombobox } from '@/components/ui/combobox'
import { FormField } from '@/components/ui/form-field'
import { Input } from '@/components/ui/input'
import { FilterOptionsEditor } from '@/components/filter-profiles/FilterOptionsEditor'
import { FILTER_PROFILES_PATH } from './filter-profile-paths'

const FORMAT_OPTIONS = FILTER_FORMATS.map(f => ({
  value: f, label: FILTER_FORMAT_LABELS[f], keywords: f === 'regex' ? 'regular expression pattern other' : FILTER_FORMAT_EXTENSIONS[f],
}))

/** The server's message when it refused the extra file endings, else null. */
function endingsError(err: unknown): string | null {
  const e = serverFieldError(err)
  return e?.field === 'extensions' ? e.message : null
}

/** The server's message when it refused the rules of a regex text configuration, else null. */
function rulesError(err: unknown): string | null {
  const e = serverFieldError(err)
  return e?.field === 'regex' ? e.message : null
}

export default function FilterProfilePage() {
  const { profileId } = useParams()
  const [params] = useSearchParams()
  const creating = profileId === undefined
  const fromId = Number(params.get('from')) || undefined
  const id = creating ? fromId : Number(profileId)

  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const profileQuery = useQuery({
    queryKey: queryKeys.filterProfiles.detail(id ?? 0),
    queryFn: () => getFilterProfile(id as number),
    enabled: !!id,
  })
  const profile = profileQuery.data

  if (id && profileQuery.isLoading) return <PageContainer><LoadingPlaceholder /></PageContainer>
  if (id && (profileQuery.error || !profile)) {
    return (
      <PageContainer>
        <Breadcrumbs items={[{ label: 'File configurations', to: FILTER_PROFILES_PATH }, { label: 'Not found' }]} />
        <LoadFailed what="file configuration" error={profileQuery.error} onRetry={() => profileQuery.refetch()} />
      </PageContainer>
    )
  }
  const canWrite = isManagerRole(me?.role)
  return (
    <ProfileEditor
      // A new version of the profile (a save, a reload) restarts the editor from it.
      key={`${creating ? 'new' : id}:${fromId ?? ''}:${profile?.updated_at ?? ''}`}
      profile={profile} creating={creating} fromId={fromId}
      readOnly={!canWrite || (!creating && !!profile?.builtin)} canCopy={canWrite}
      onReload={() => profileQuery.refetch()}
    />
  )
}

function ProfileEditor({ profile, creating, fromId, readOnly, canCopy, onReload }: {
  profile: FilterProfile | undefined
  creating: boolean
  fromId: number | undefined
  readOnly: boolean
  canCopy: boolean
  onReload: () => void
}) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const initial = useMemo((): FilterProfileForm => ({
    name: profile ? (creating ? `${profile.name} (copy)` : profile.name) : '',
    format: profile?.format ?? '',
    // A copy never takes the endings of the one it copies: each ending
    // belongs to one configuration.
    extensions: creating ? [] : profile?.extensions ?? [],
    options: valuesOf(profile?.options),
  }), [profile, creating])
  const { control, register, handleSubmit, setValue, setError, clearErrors, formState: { errors } } = useForm<FilterProfileForm>({
    resolver: zodResolver(filterProfileSchema),
    defaultValues: initial,
  })
  useScrollToError(errors)
  const [name, format, extensions, options] = useWatch({ control, name: ['name', 'format', 'extensions', 'options'] })
  // The server's refusal of a save: a stale version or a name taken meanwhile.
  // It is about the form as it was saved, so any change takes it away.
  const [conflict, setConflict] = useState<string | null>(null)
  // By content: the watched values are fresh copies on each render.
  useOnChange([name, extensions.join(), JSON.stringify(options)], () => setConflict(null))
  // An ending refused on save is about the list as it was; a change takes it away.
  useOnChange([extensions.join()], () => clearErrors('extensions'))

  const knownFormat = isFilterFormat(format) ? format : undefined
  const dirty = creating || name.trim() !== initial.name || extensions.join() !== initial.extensions.join() ||
    (!!knownFormat && JSON.stringify(optionsOf(knownFormat, options)) !== JSON.stringify(optionsOf(knownFormat, initial.options)))

  const saveMut = useMutationWithToast({
    mutationFn: (v: FilterProfileForm) => {
      if (!isFilterFormat(v.format)) throw new Error('Choose a format.')
      const opts = optionsOf(v.format, v.options)
      return creating || !profile
        ? createFilterProfile({ name: v.name, format: v.format, options: opts, from: fromId, extensions: v.extensions })
        : updateFilterProfile(profile.id, { name: v.name, options: opts, extensions: v.extensions, updated_at: profile.updated_at })
    },
    successMessage: creating ? 'File configuration created' : 'File configuration saved',
    errorMessage: 'Failed to save the file configuration',
    // An error about one field shows under it; a stale save shows the banner.
    errorToast: err => !endingsError(err) && !rulesError(err) && !(err instanceof ApiError && err.status === 409 && !creating),
    // Project and template settings name the profiles they use.
    invalidateKeys: [queryKeys.filterProfiles.lists, queryKeys.project.allSettings, queryKeys.template.all],
    // Create and Save both go back to the list.
    onSuccess: saved => {
      queryClient.setQueryData(queryKeys.filterProfiles.detail(saved.id), saved)
      navigate(FILTER_PROFILES_PATH)
    },
    onError: err => {
      const ending = endingsError(err)
      const rules = rulesError(err)
      if (ending) setError('extensions', { type: 'server', message: ending })
      else if (rules) setError('options.regexRules', { type: 'server', message: rules })
      else if (err instanceof ApiError && err.status === 409 && !creating) setConflict(err.message)
    },
  })
  const save = handleSubmit(v => saveMut.mutate(v))
  // A copy keeps the format of the profile it copies.
  const pickFormat = creating && !fromId
  // The configurations a new one can start from, format by format.
  const { profiles, error: profilesError, refetch: refetchProfiles } = useFilterProfiles()
  const copyOptions = useMemo(() => sortFilterProfiles(profiles).filter(p => isFilterFormat(p.format)).map(p => ({
    value: String(p.id),
    label: profileLabel(p),
    group: p.format,
    chip: FILTER_FORMAT_LABELS[p.format as FilterFormat],
    keywords: `${FILTER_FORMAT_LABELS[p.format as FilterFormat]} ${FILTER_FORMAT_EXTENSIONS[p.format as FilterFormat]}`,
  })), [profiles])

  return (
    <PageContainer>
      <Breadcrumbs
        items={[
          { label: 'File configurations', to: FILTER_PROFILES_PATH },
          {
            label: creating ? 'New file configuration' : (
              <span className="flex min-w-0 items-center gap-2">
                <EditableTitle name={name} canEdit={!readOnly} onRename={n => setValue('name', n, { shouldDirty: true })}
                  data-testid="filter-profile-rename" />
              </span>
            ),
          },
        ]}
        trailing={!creating && profile?.builtin && <Chip>Built-in</Chip>}
        actions={(
          <div className="flex gap-2">
            {!creating && profile && canCopy && (
              <DuplicateButton withText onClick={() => navigate(`${FILTER_PROFILES_PATH}/new?from=${profile.id}`)} data-testid="filter-profile-copy" />
            )}
            {!readOnly && (
              <Button onClick={save} disabled={saveMut.isPending || !dirty}
                disabledReason={saveMut.isPending || dirty ? undefined : NOTHING_CHANGED_REASON} data-testid="filter-profile-save">
                {saveMut.isPending ? 'Saving…' : creating ? 'Create' : 'Save'}
              </Button>
            )}
          </div>
        )}
      />
      {!creating && profile?.builtin && (
        <p className="mb-4 text-sm text-muted-foreground" data-testid="filter-profile-builtin-note">
          Built-in — duplicate it to make changes.{profile.description && ` ${profile.description}`}
        </p>
      )}
      {!creating && errors.name && <Alert tone="error" className="mb-4">{errors.name.message}</Alert>}
      {conflict && (
        <Alert tone="error" className="mb-4" title="Your changes are not saved">
          <span className="flex items-center justify-between gap-3" data-testid="filter-profile-conflict">
            {conflict}
            <Button variant="outline" size="sm" onClick={onReload}>Reload</Button>
          </span>
        </Alert>
      )}
      <div className="grid gap-6">
        <SettingsCard title="Settings">
          <div className="grid gap-4">
            {creating && (
              <FormField label="Copy from (optional)">
                {profilesError ? (
                  <LoadFailed what="file configurations" error={profilesError} onRetry={() => refetchProfiles()} />
                ) : (
                  <>
                    {/* The copy restarts the form from the picked configuration: its format and its options. */}
                    <Combobox value={fromId ? String(fromId) : ''} options={copyOptions} clearable
                      onChange={v => navigate(v ? `${FILTER_PROFILES_PATH}/new?from=${v}` : `${FILTER_PROFILES_PATH}/new`, { replace: true })}
                      placeholder="Create from scratch" aria-label="Copy from" className="w-full"
                      data-testid="filter-profile-copy-from" />
                    <p className="mt-1 text-xs text-muted-foreground">
                      Starts the new configuration with the format and options of the one you pick.
                    </p>
                  </>
                )}
              </FormField>
            )}
            {creating && (
              <FormField label="Name" required error={errors.name?.message}>
                <Input {...register('name')} data-testid="filter-profile-name" />
              </FormField>
            )}
            <FormField label="Format" required={pickFormat} error={errors.format?.message}>
              {pickFormat ? (
                <div data-field="format">
                  <Controller control={control} name="format" render={({ field }) => (
                    <Combobox value={field.value} options={FORMAT_OPTIONS} searchable={false}
                      onChange={picked => {
                        field.onChange(picked)
                        // XML and MadCap Flare share the XML fields; each starts from its own defaults.
                        if (isFilterFormat(picked) && hasXMLOptions(picked)) setValue('options', { ...options, ...xmlDefaultValues(picked) })
                        // MadCap Flare configurations take no extra endings, and the field hides for them.
                        if (picked === 'flare') setValue('extensions', [])
                      }}
                      placeholder="Choose a format" aria-label="Format" aria-invalid={!!errors.format} className="w-full"
                      data-testid="filter-profile-format" />
                  )} />
                </div>
              ) : (
                <p className="py-1.5 text-sm" data-testid="filter-profile-format-label">
                  {knownFormat ? FILTER_FORMAT_LABELS[knownFormat] : ''}
                </p>
              )}
              {knownFormat && (
                <p className="mt-1 text-xs text-muted-foreground">Files: {filterFormatHint(knownFormat, extensions)}</p>
              )}
            </FormField>
            {/* MadCap Flare files are told apart by their content; a built-in has none. */}
            {knownFormat && knownFormat !== 'flare' && !(readOnly && profile?.builtin) && (
              <FormField label={knownFormat === 'regex' ? 'File endings' : 'Extra file endings'} required={knownFormat === 'regex' && !readOnly}
                error={errors.extensions?.message} hint="Files with these endings are read with this configuration.">
                <div data-field="extensions">
                  <Controller control={control} name="extensions" render={({ field }) => (
                    <MultiCombobox value={field.value} options={field.value.map(e => ({ value: e, label: e }))} wrap disabled={readOnly}
                      placeholder="None" searchPlaceholder={`Type an ending, such as ${knownFormat === 'regex' ? '.lng' : '.arb'}`}
                      createOptionLabel={text => `Add ${normalizeFileEnding(text)}`}
                      onCreateOption={text => {
                        const added = addFileEnding(field.value, text)
                        if ('error' in added) setError('extensions', { type: 'manual', message: added.error })
                        else field.onChange(added.endings)
                      }}
                      onChange={field.onChange} aria-label="Extra file endings" aria-invalid={!!errors.extensions}
                      data-testid="filter-profile-extensions" />
                  )} />
                </div>
              </FormField>
            )}
          </div>
        </SettingsCard>
        <SettingsCard title="Import options">
          <div data-field="options" data-guide="filter_profiles.options">
            {knownFormat ? (
              <Controller control={control} name="options" render={({ field }) => (
                <FilterOptionsEditor format={knownFormat} value={field.value} readOnly={readOnly}
                  onChange={patch => field.onChange({ ...field.value, ...patch })}
                  errors={{
                    sheets: errors.options?.sheets?.message, columns: errors.options?.columns?.message,
                    targetColumns: errors.options?.targetColumns?.message, contextColumn: errors.options?.contextColumn?.message,
                    limitColumn: errors.options?.limitColumn?.message,
                    htmlAttributes: errors.options?.htmlAttributes?.message,
                    xmlInline: errors.options?.xmlInline?.message, xmlNoTranslate: errors.options?.xmlNoTranslate?.message,
                    xmlRefElements: errors.options?.xmlRefElements?.message, xmlRefAttributes: errors.options?.xmlRefAttributes?.message,
                    xmlSkip: errors.options?.xmlSkip?.message, xmlAttributes: errors.options?.xmlAttributes?.message,
                    xmlLimit: errors.options?.xmlLimitName?.message,
                    svgSkip: errors.options?.svgSkip?.message, svgNoTranslate: errors.options?.svgNoTranslate?.message, tagPatterns: errors.options?.tagPatterns?.message,
                    jsonExcludeKeys: errors.options?.jsonExcludeKeys?.message, regexRules: errors.options?.regexRules?.message,
                  }} />
              )} />
            ) : (
              <p className="text-sm text-muted-foreground">Choose a format to see its options.</p>
            )}
          </div>
        </SettingsCard>
      </div>
    </PageContainer>
  )
}
