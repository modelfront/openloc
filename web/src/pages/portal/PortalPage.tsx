import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Code, FileText, MessageSquare } from 'lucide-react'
import { getMe, type PortalConfig, type PortalRequest, type PortalSetup } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { usePortalConfig, usePortalDraft, usePortalRequest, usePortalSetups } from '@/hooks/usePortal'
import { parseIdList } from '@/lib/id-list'
import {
  PORTAL_DOCS_PATH, PORTAL_NOT_SET_UP_ADMIN_MESSAGE, PORTAL_NOT_SET_UP_MESSAGE, PORTAL_SETTINGS_PATH, preselectSetupId,
} from '@/lib/portal'
import { isPortalHost } from '@/lib/portal-host'
import { isAdminRole } from '@/lib/roles'
import { TextLink } from '@/components/ui/text-link'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { EmptyState } from '@/components/layout/EmptyState'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useElementHeight } from '@/hooks/useElementHeight'
import { PortalForm } from './PortalForm'
import { PortalSetupPicker } from './PortalSetupPicker'
import { PortalAIPanel, PortalAPIPanel } from './PortalConnectPanels'
import { PortalResult } from './PortalResult'
import { TextResult, type TextEntry } from './TextResult'
import { RecentProjects } from './RecentProjects'
import { PortalTabs } from './PortalTabs'

/**
 * The Portal page's Translate tab: a text or files in, machine translation out. Every
 * role but linguist may use it once an admin has set it up; customers use nothing else
 * but the CAT editor on their own file requests.
 * The request just sent lives in `?request=`, so a reload or a link keeps it;
 * the editor opens in its own tab, so a visit there keeps it too. Files sent
 * next join it while its workflow and languages stay the same. Recent projects
 * below lists the user's latest requests, so a finished file is one click
 * away later. A text is translated on the spot and shows until the next one.
 */
export default function PortalPage() {
  usePageTitle('Portal')
  const config = usePortalConfig()
  const ready = !!config.data?.ready
  const setups = usePortalSetups(ready)
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })

  const draft = usePortalDraft()

  const body = () => {
    if (config.isError) return <LoadFailed what="translation portal" error={config.error} onRetry={() => config.refetch()} />
    if (me.isError) return <LoadFailed what="your account" error={me.error} onRetry={() => me.refetch()} />
    if (!config.data || !me.data) return <LoadingPlaceholder />
    if (!ready) return <NotSetUp canSetUp={isAdminRole(me.data.role) && !isPortalHost()} />
    if (setups.isError) return <LoadFailed what="portal setups" error={setups.error} onRetry={() => setups.refetch()} />
    if (draft.isError) return <LoadFailed what="your draft" error={draft.error} onRetry={() => draft.refetch()} />
    if (!setups.data || draft.data === undefined) return <LoadingPlaceholder />
    return <PortalWorkspace config={config.data} setups={setups.data} draft={draft.data} role={me.data.role} />
  }

  return (
    <PageContainer>
      {ready ? body() : <><PageHeader title="Portal" /><PortalTabs role={me.data?.role} />{body()}</>}
    </PageContainer>
  )
}

/**
 * The portal before an admin has published a setup. An owner or admin gets a
 * link to set it up, except on the Portal's own host, which has no settings;
 * everyone gets the help page on what the portal does.
 */
function NotSetUp({ canSetUp }: { canSetUp: boolean }) {
  return (
    <EmptyState
      message={canSetUp ? PORTAL_NOT_SET_UP_ADMIN_MESSAGE : PORTAL_NOT_SET_UP_MESSAGE}
      action={
        <span className="mt-1 block">
          {canSetUp && <><TextLink to={PORTAL_SETTINGS_PATH}>Set up the portal</TextLink> · </>}
          <TextLink to={PORTAL_DOCS_PATH} newTab>What the portal does</TextLink>
        </span>
      }
    />
  )
}

function PortalWorkspace({ config, setups, draft, role }: {
  config: PortalConfig
  setups: PortalSetup[]
  draft: PortalRequest | null
  role?: string
}) {
  const [params, setParams] = useSearchParams()
  const selected = parseIdList(params.get('request'))
  // New files join the one request open above while they match it.
  const current = usePortalRequest(selected.length === 1 ? selected[0] : null).data
  const open = (ids: number[]) => setParams(p => {
    if (ids.length > 0) p.set('request', ids.join(','))
    else p.delete('request')
    return p
  })
  // What was just sent is pointed at, each time something is sent to it (files
  // join the same request); a request opened by link does not move the page.
  const [filesRef, filesHeight] = useElementHeight()
  const [justSent, setJustSentState] = useState<{ id: number | string; at: number } | null>(null)
  const setJustSent = (id: number | string) => setJustSentState({ id, at: Date.now() })
  const sentAt = (id: number | string) => (justSent?.id === id ? justSent.at : undefined)
  const closeOne = (id: number) => open(selected.filter(x => x !== id))

  const [shownText, setShownText] = useState<TextEntry | null>(null)

  // The workflow is the draft's while one waits (its files were made with
  // it), else the user's pick while it is still offered, else their last
  // choice, else the org's default.
  const [picked, setSetupId] = useState('')
  const setupId = (() => {
    if (draft?.setup_id != null && setups.some(s => s.id === draft.setup_id)) return String(draft.setup_id)
    if (picked && setups.some(s => String(s.id) === picked)) return picked
    const id = preselectSetupId(setups, config.last_setup_id)
    return id == null ? '' : String(id)
  })()
  const setup = setups.find(s => String(s.id) === setupId) ?? setups.find(s => s.is_default)

  return (
    <div className="space-y-5">
      <PageHeader
        title="Portal"
        actions={<PortalSetupPicker setups={setups} value={setupId} onChange={setSetupId}
          disabled={!!draft} disabledReason="Remove the waiting files to change the setup" />}
      />
      <PortalTabs role={role} />
      <SettingsCard title="New translation" hideHeader>
        <Tabs defaultValue="files">
          <TabsList variant="nav">
            <TabsTrigger value="files" data-testid="portal-tab-files"><FileText />Files or text</TabsTrigger>
            <TabsTrigger value="ai" data-testid="portal-tab-ai"><MessageSquare />From AI chat</TabsTrigger>
            <TabsTrigger value="api" data-testid="portal-tab-api"><Code />API</TabsTrigger>
          </TabsList>
          {/* The other tabs keep the height of Files or text, so the page
              below does not jump when the tab changes; their content sits in
              the middle of that height. */}
          <TabsContent value="files" className="pt-3" ref={filesRef} data-testid="portal-tab-panel-files">
            <PortalForm
              config={config}
              setup={setup}
              current={current}
              draft={draft}
              onSent={req => { setJustSent(req.id); setShownText(null); open([req.id]) }}
              onTranslated={(result, text) => {
                const entry: TextEntry = { ...result, id: `${Date.now()}`, text }
                setJustSent(entry.id)
                setShownText(entry)
                open([])
              }}
            />
          </TabsContent>
          <TabsContent value="ai" className="flex flex-col justify-center pt-3" style={{ minHeight: filesHeight ?? undefined }} data-testid="portal-tab-panel-ai"><PortalAIPanel /></TabsContent>
          <TabsContent value="api" className="flex flex-col justify-center pt-3" style={{ minHeight: filesHeight ?? undefined }} data-testid="portal-tab-panel-api"><PortalAPIPanel /></TabsContent>
        </Tabs>
      </SettingsCard>
      {shownText && (
        <TextResult
          entry={shownText}
          justSent={sentAt(shownText.id)}
          onRemove={() => setShownText(null)}
        />
      )}
      {selected.map(id => (
        <PortalResult key={id} requestId={id} onDeleted={() => closeOne(id)} justSent={sentAt(id)} />
      ))}
      <RecentProjects exclude={selected} />
    </div>
  )
}
