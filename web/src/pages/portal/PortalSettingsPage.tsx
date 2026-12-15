import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useQuery } from '@tanstack/react-query'
import { getMe, type PortalOrgSetup } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { usePortalSettings, useSavePortalSettings } from '@/hooks/usePortal'
import { useSavedFlash } from '@/hooks/useSavedFlash'
import { useDebouncedCallback } from '@/hooks/useDebouncedCallback'
import { DRAFT_SAVE_DELAY_MS } from '@/hooks/useProjectDraft'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { SaveStatus } from '@/components/ui/save-status'
import { chipTextClass } from '@/components/ui/chip'
import { TextLink } from '@/components/ui/text-link'
import { PortalTabs } from './PortalTabs'
import { PortalSetupsCard } from './PortalSetupsCard'
import { fromForm, portalSettingsSchema, toForm, type PortalSettingsForm } from './portal-settings-form'

/**
 * The Portal page's Settings tab (owner/admin; App.tsx guards the route): the
 * setups the translation portal offers. The portal is always on; it
 * translates once it has a setup.
 */
export default function PortalSettingsPage() {
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const settings = usePortalSettings()
  // One object per fetched value, so the editor resets only when the stored settings change.
  const initial = useMemo(() => (settings.data ? toForm(settings.data) : null), [settings.data])
  return (
    <PageContainer>
      <PageHeader title="Portal" documentTitle="Portal settings" />
      <PortalTabs role={me.data?.role} />
      {settings.isError && !settings.data ? (
        <LoadFailed what="portal settings" error={settings.error} onRetry={() => settings.refetch()} />
      ) : !initial ? (
        <LoadingPlaceholder />
      ) : (
        <PortalSettingsEditor initial={initial} candidates={settings.data?.candidates ?? []} published={settings.data?.org_setups ?? []} />
      )}
    </PageContainer>
  )
}

/**
 * The setups, saved as they change: a change saves after a short pause (typing
 * saves once, not per key), one request at a time so they land in order, and
 * a pause still waiting when the page closes saves at once. Nothing saves
 * while a setup has a problem; the status says so until it is fixed. A failed
 * save says so too, with Try again, until a save lands.
 */
function PortalSettingsEditor({ initial, candidates, published }: {
  initial: PortalSettingsForm
  candidates: PortalOrgSetup[]
  published: PortalOrgSetup[]
}) {
  const { control, register, watch, setValue, getValues, reset, formState: { errors, isValid } } = useForm<PortalSettingsForm>({
    resolver: zodResolver(portalSettingsSchema),
    defaultValues: initial,
    mode: 'onChange',
  })
  const save = useSavePortalSettings()
  const [saved, flash] = useSavedFlash()
  const [saving, setSaving] = useState(0)
  // The last save failed: the status says so, with Try again, until one lands.
  const [failed, setFailed] = useState(false)
  // What the server holds, as sent: a change back to it is not saved again.
  const lastSaved = useRef(JSON.stringify(fromForm(initial)))
  // The body of the newest save sent or waiting.
  const newest = useRef('')
  // Saves run one after another: the server replaces all setups each time.
  const queue = useRef<Promise<unknown>>(Promise.resolve())

  const saveNow = useCallback(() => {
    const parsed = portalSettingsSchema.safeParse(getValues())
    if (!parsed.success) return
    const body = fromForm(parsed.data)
    const key = JSON.stringify(body)
    if (key === lastSaved.current) return
    lastSaved.current = key
    newest.current = key
    setSaving(n => n + 1)
    queue.current = queue.current
      .then(() => save.mutateAsync(body))
      .then(() => {
        // Only the newest save says what the server will hold: an older one
        // landing while a newer one waits must not stand for it.
        if (newest.current === key) lastSaved.current = key
        setFailed(false)
        flash()
      }, () => {
        // Nothing known is on the server now: the next change, or Try
        // again, sends the whole list.
        lastSaved.current = ''
        setFailed(true)
      })
      .finally(() => setSaving(n => n - 1))
  }, [getValues, save, flash])
  const debounced = useDebouncedCallback(saveNow, DRAFT_SAVE_DELAY_MS)
  useEffect(() => {
    const sub = watch(() => debounced())
    return () => sub.unsubscribe()
  }, [watch, debounced])
  useEffect(() => () => debounced.flush(), [debounced])

  // Settings changed elsewhere (another tab, another admin) come in, unless
  // they are this page's own save coming back.
  useEffect(() => {
    const key = JSON.stringify(fromForm(initial))
    if (key !== lastSaved.current && saving === 0) {
      lastSaved.current = key
      reset(initial)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only when the stored settings change
  }, [initial])

  // From the saved settings: the portal translates with what is stored.
  const ready = initial.org_setups.length > 0
  // What still keeps the setups from saving, in the form's own words: a new
  // setup is not wrong, only not finished, so this is no error.
  const missing = isValid ? undefined : portalSettingsSchema.safeParse(getValues()).error?.issues[0]?.message
  const status = missing
    ? <span role="status" className="text-xs text-muted-foreground" data-testid="portal-settings-status">Not saved yet: {missing.charAt(0).toLowerCase() + missing.slice(1)}</span>
    : failed && saving === 0
      ? (
        <span role="status" className="text-xs" data-testid="portal-settings-status">
          <span className={chipTextClass('red')}>Not saved: the save failed.</span>
          {' '}<TextLink onClick={saveNow} className="text-xs">Try again</TextLink>
        </span>
      )
      : <span data-testid="portal-settings-status"><SaveStatus saving={saving > 0} saved={saved} /></span>

  return (
    <div data-testid="portal-settings-form">
      <PortalSetupsCard
        ready={ready}
        status={status}
        candidates={candidates} published={published} control={control} register={register} watch={watch} setValue={setValue} errors={errors} />
    </div>
  )
}
