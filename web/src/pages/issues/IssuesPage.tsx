import { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { useShownMode } from '@/hooks/useShownMode'
import { createEmbedPass, createTeamEmbedPass, isTeamViewRefused } from '@/api'
import { useAppearance } from '@/hooks/useAppearance'
import { useAppConfig } from '@/pages/docs/DocsHost'
import { PageContainer } from '@/components/layout/PageContainer'
import { PageHeader } from '@/components/layout/PageHeader'
import { LoadingPlaceholder } from '@/components/layout/LoadingPlaceholder'
import { LoadFailed } from '@/components/layout/LoadFailed'
import { EmptyState } from '@/components/layout/EmptyState'
import { ReportIssueDialog } from '@/components/issues/ReportIssueDialog'
import { queryKeys } from '@/lib/query-keys'
import { Alert } from '@/components/ui/alert'
import { TextLink } from '@/components/ui/text-link'
import {
  TRACKER_FRAME_SANDBOX, appPathOf, framePathOf, issueIdOf, readTrackerMessage, trackerLook, withPaletteAnchors,
  type TrackerView,
} from '@/lib/tracker-embed'

/** How long the tracker's page may take to say it is ready before the page offers a retry. */
const READY_TIMEOUT_MS = 20_000

/**
 * Reported issues: `/issues` and `/issues/:issueId`, for every role. The list
 * and the issue pages are the issue tracker's own, framed here; the report
 * form stays the app's. Without tracker access (no store connection, a
 * refused key) the page says so instead.
 */
export default function IssuesPage() {
  const { data: config, isLoading } = useAppConfig()
  if (isLoading) return <PageContainer><LoadingPlaceholder /></PageContainer>
  if (!config?.issues) {
    return (
      <PageContainer>
        <PageHeader title="Reported issues" />
        <EmptyState message="Reported issues are not available on this server right now. Ask your platform admin to check the Store connection." />
      </PageContainer>
    )
  }
  return <TrackerFrame trackerUrl={config.tracker_url} />
}

function originOf(url: string): string | null {
  try {
    return new URL(url).origin
  } catch {
    return null
  }
}

/**
 * The tracker's pages in a frame: the member's view at `/issues`, or the
 * support team's view (`view="team"`, every org's issues) at
 * `/platform/issues`, for a platform admin of a server that offers it.
 */
export function TrackerFrame({ trackerUrl, view = 'member' }: { trackerUrl: string; view?: TrackerView }) {
  const location = useLocation()
  const navigate = useNavigate()
  const mode = useShownMode() ?? 'light'
  const { appearance } = useAppearance()
  const look = useMemo(() => trackerLook(mode, appearance), [mode, appearance])
  const frame = useRef<HTMLIFrameElement>(null)
  // The path the tracker's page last showed: an address it moved to needs no
  // new pass; any other (a link, the Back button) opens the frame there.
  // target is the page the next pass opens: where the user is now.
  const [framePath, setFramePath] = useState<string | null>(null)
  const [target, setTarget] = useState(location.pathname)
  const [load, setLoad] = useState(0)
  const [seenPath, setSeenPath] = useState(location.pathname)
  if (location.pathname !== seenPath) {
    setSeenPath(location.pathname)
    if (location.pathname !== framePath) {
      setTarget(location.pathname)
      setFramePath(null)
      setLoad(n => n + 1)
    }
  }
  // The frame address the page said ready for, and the one it never did.
  const [readyUrl, setReadyUrl] = useState<string | null>(null)
  const [lateUrl, setLateUrl] = useState<string | null>(null)
  const [reporting, setReporting] = useState(false)

  // A pass opens the pages once: never reused from a cache or fetched again on
  // focus. A new one comes on a new load or look, for the page in target.
  const pass = useQuery({
    queryKey: queryKeys.issues.embedPass(view, JSON.stringify(look), load),
    queryFn: () => (view === 'team' ? createTeamEmbedPass : createEmbedPass)(
      { issue_id: issueIdOf(framePathOf(view, target)), theme: look.theme, palette: look.palette }),
    gcTime: 0, staleTime: Infinity, retry: false, refetchOnWindowFocus: false, refetchOnReconnect: false,
  })
  // Only the tracker's own origin is framed and trusted for messages.
  const foreign = pass.data !== undefined && originOf(pass.data.url) !== originOf(trackerUrl)
  const url = pass.data && !foreign ? withPaletteAnchors(pass.data.url, look.anchors) : null
  const origin = url ? originOf(url) : null
  const ready = url !== null && readyUrl === url
  const late = url !== null && lateUrl === url && !ready

  useEffect(() => {
    if (!url) return
    const timer = setTimeout(() => setLateUrl(url), READY_TIMEOUT_MS)
    return () => clearTimeout(timer)
  }, [url])

  useEffect(() => {
    if (!origin) return
    const onMessage = (e: MessageEvent) => {
      const m = readTrackerMessage(e, origin, frame.current?.contentWindow)
      if (!m) return
      switch (m.type) {
        case 'ready': setReadyUrl(url); break
        case 'report': setReporting(true); break
        case 'expired': setLoad(n => n + 1); break
        case 'route': {
          const path = appPathOf(view, m.path)
          setFramePath(path)
          setTarget(path)
          if (path !== window.location.pathname) navigate(path)
          break
        }
      }
    }
    window.addEventListener('message', onMessage)
    return () => window.removeEventListener('message', onMessage)
  }, [origin, url, navigate, view])

  const retry = () => setLoad(n => n + 1)
  const refused = pass.isError && isTeamViewRefused(pass.error)
  return (
    <PageContainer width="full">
      {refused && <TeamViewRefused trackerUrl={trackerUrl} />}
      {pass.isError && !refused && <LoadFailed what="issue pages" error={pass.error} onRetry={retry} />}
      {foreign && <LoadFailed what="issue pages" error={new Error('The address given is not the issue tracker’s own.')} />}
      {late && (
        <LoadFailed what="issue pages" error={new Error('The issue tracker did not answer.')} onRetry={retry} />
      )}
      {!pass.isError && !foreign && !late && !ready && <LoadingPlaceholder />}
      {url && (
        <iframe
          ref={frame}
          key={url}
          src={url}
          title="Reported issues"
          data-testid="issues-frame"
          sandbox={TRACKER_FRAME_SANDBOX}
          allow="clipboard-write"
          referrerPolicy="no-referrer"
          className={ready ? 'w-full flex-1 border-0' : 'hidden'}
        />
      )}
      <ReportIssueDialog open={reporting} onClose={() => setReporting(false)} onCreated={retry} />
    </PageContainer>
  )
}

/**
 * The tracker gives the support team's view to team members only: someone on
 * the team with an account there. The page says how to get one, and where the
 * member's own issues are.
 */
function TeamViewRefused({ trackerUrl }: { trackerUrl: string }) {
  return (
    <>
      <PageHeader title="Reported issues" />
      <Alert tone="warning" title="The support team’s view is not open to your account." data-testid="issues-team-refused">
        <p>
          It opens for support team members who have signed in to the issue tracker.{' '}
          <TextLink href={trackerUrl} newTab>Sign in to the issue tracker</TextLink> once, then open this page again.
          Your organization’s issues are in <TextLink to="/issues">Reported issues</TextLink>.
        </p>
      </Alert>
    </>
  )
}
