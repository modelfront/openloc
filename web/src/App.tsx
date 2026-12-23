import { useState, useEffect, Suspense } from 'react'
import { Routes, Route, Navigate, useParams } from 'react-router-dom'
import { lazyWithReload } from '@/lib/lazy-reload'
import { EditorRoutePage } from '@/components/editor/EditorRoutePage'
import ProjectList from './pages/ProjectList'
import GetStartedPage, { HomeRedirect } from './pages/GetStartedPage'
import ProjectCreate from './pages/ProjectCreate'
import ProjectDetail from './pages/ProjectDetail'
const DocumentPreviewPage = lazyWithReload(() => import('./pages/DocumentPreviewPage'), 'DocumentPreviewPage')
// Lazy-load the /debug component gallery — hidden dev tool, kept out of the
// main bundle so it costs production users nothing.
const DebugPage = lazyWithReload(() => import('./pages/DebugPage'), 'DebugPage')
// /logs — the org's own integration requests; /platform/logs — every org's,
// live. Lazy: few users open either.
const LLMCallsPage = lazyWithReload(() => import('./pages/LLMCallsPage'), 'LLMCallsPage')
const LLMCallPage = lazyWithReload(() => import('./pages/LLMCallPage'), 'LLMCallPage')
const LLMDebugPage = lazyWithReload(() => import('./pages/LLMDebugPage'), 'LLMDebugPage')
// /docs — in-app user documentation. Lazy so the Markdown
// renderer and docs UI stay out of the main bundle for users who never open it.
const DocsPage = lazyWithReload(() => import('./pages/docs/DocsPage'), 'DocsPage')
const PublicDocsPage = lazyWithReload(() => import('./pages/docs/PublicDocsPage'), 'PublicDocsPage')
const PublicApiDocsPage = lazyWithReload(() => import('./pages/api-docs/PublicApiDocsPage'), 'PublicApiDocsPage')
const ApiDocsPage = lazyWithReload(() => import('./pages/api-docs/ApiDocsPage'), 'ApiDocsPage')
import TMList from './pages/TMList'
import TMBrowser from './pages/TMBrowser'
import TMProfileDetail from './pages/TMProfileDetail'
import TerminologyList from './pages/TerminologyList'
import NotificationBell from './components/NotificationBell'
import { OrgSwitcher } from './components/OrgSwitcher'
import { ThemeToggle } from './components/layout/ThemeToggle'
import { HeaderDecorations, HeaderIcons } from './components/layout/HeaderDecorations'
import TerminologyBrowser from './pages/TerminologyBrowser'
import MTRoutersPage from './pages/mt/MTRoutersPage'
import MTEnginesPage from './pages/mt/MTEnginesPage'
import MTPromptsPage from './pages/mt/MTPromptsPage'
import MTCallsPage from './pages/mt/MTCallsPage'
import AIRoutersPage from './pages/ai/AIRoutersPage'
import AIEnginesPage from './pages/ai/AIEnginesPage'
import AIPromptsPage from './pages/ai/AIPromptsPage'
import AICallsPage from './pages/ai/AICallsPage'
import PromptDetailPage from './pages/ai/PromptDetailPage'
import TemplateList from './pages/TemplateList'
import QAProfilesPage from './pages/qa-profiles/QAProfilesPage'
import QAProfilePage from './pages/qa-profiles/QAProfilePage'
import TemplateDetail from './pages/TemplateDetail'
import TemplateCreate from './pages/TemplateCreate'
import WorkflowList from './pages/workflows/WorkflowList'
import StepLibrary from './pages/workflows/StepLibrary'
import LoginPage from './pages/LoginPage'
import SetupPage from './pages/SetupPage'
import OrgPicker from './pages/OrgPicker'
import CreateOrgPage from './pages/CreateOrgPage'
import AwaitingApproval from './pages/AwaitingApproval'
import SignInRequired from './pages/SignInRequired'
import StoreTermsRequired from './pages/StoreTermsRequired'
import StartTrial, { StartTrialRedirect } from './pages/StartTrial'
import { OrgFromAddress } from './components/OrgFromAddress'
import TwoStepLoginPage from './pages/TwoStepLoginPage'
import PlatformOrgs from './pages/PlatformOrgs'
import IntegrationsStorePage from './pages/IntegrationsStorePage'
import AppStoreComingSoonPage from './pages/AppStoreComingSoonPage'
import IssuesPage from './pages/issues/IssuesPage'
import { PlatformIssuesPage } from './pages/issues/PlatformIssuesPage'
import { UserMenu } from './components/layout/UserMenu'
import { PORTAL_SIGN_IN_PATH, SELECT_ORG_PATH, SIGN_IN_PATH } from './lib/auth-paths'
import { rememberPortalSignIn, signInPath } from './lib/sign-in-page'
import { isPortalHost, portalIsElsewhere, translateOnly } from './lib/portal-host'
import { PortalHostGate } from './components/auth/PortalHostGate'
import { MovedRoute } from './components/layout/MovedRoute'
import AcceptInvite from './pages/AcceptInvite'
import ForgotPassword from './pages/ForgotPassword'
import ResetPassword from './pages/ResetPassword'
import ConfirmEmail from './pages/ConfirmEmail'
import { NavRail } from './components/layout/NavRail'
import { ErrorBoundary } from './components/ErrorBoundary'
import { LoadingPlaceholder } from './components/layout/LoadingPlaceholder'
import { setIdentity as setErrtrackIdentity } from './lib/errtrack'
import { PaletteProvider } from './components/PaletteProvider'
import { DateTimeFormatScope } from './components/DateTimeFormatScope'
import { DocsLayout } from './pages/docs/DocsLayout'
import { StoreDeveloperBanner } from './components/layout/StoreDeveloperBanner'
import { useAppConfig } from './pages/docs/DocsHost'
import SettingsPage from './pages/SettingsPage'
import PeoplePage from './pages/org/people/PeoplePage'
import MemberPage from './pages/org/people/MemberPage'
import VendorOrgPage from './pages/org/people/VendorOrgPage'
import CustomerDomainPage from './pages/org/people/CustomerDomainPage'
import CustomerPage from './pages/org/people/CustomerPage'
import OrgSettingsPage from './pages/org/OrgSettingsPage'
import OrgUsagePage from './pages/org/OrgUsagePage'
import MCPSettingsPage from './pages/MCPSettingsPage'
import APIPage from './pages/APIPage'
import LabelsPage from './pages/LabelsPage'
import { DashboardsPage, DashboardsLanding } from './pages/DashboardsPage'
import { PinnedDashboardPage } from './pages/PinnedDashboardPage'
import { IntegrationsPage } from './pages/IntegrationsPage'
import ConnectorSignInPage from './pages/integrations/ConnectorSignInPage'
import NewConnectionPage from './pages/integrations/NewConnectionPage'
import ConnectionPage from './pages/integrations/ConnectionPage'
import IntegrationPage from './pages/integrations/IntegrationPage'
import { DashboardPage } from './pages/DashboardPage'
import { ChartPage } from './pages/ChartPage'
import { SharedChartPage } from './pages/SharedChartPage'
import TasksPage from './pages/TasksPage'
import NotificationsPage from './pages/NotificationsPage'
import LearnPage from './pages/LearnPage'
import AboutPage from './pages/AboutPage'
import SegmentationProfilesPage from './pages/segmentation/SegmentationProfilesPage'
import SegmentationProfilePage from './pages/segmentation/SegmentationProfilePage'
import FilterProfilesPage from './pages/filter-profiles/FilterProfilesPage'
import FilterProfilePage from './pages/filter-profiles/FilterProfilePage'
import { ORG_TEAM_PATH, ORG_VENDORS_LIST_PATH } from './pages/org/org-paths'
import { ChatPanel } from './components/chat/ChatPanel'
import { ChatDemoPanel } from './components/chat/ChatDemoPanel'
import { TourFromURL } from './components/guide/TourFromURL'
import TourEntryPage from './components/guide/TourEntryPage'
import { tourFromHash, tourPath } from './lib/demo'
import { AppFrame } from './components/layout/AppFrame'
import { AppBanners, PortalBanners } from './components/layout/SessionBanners'
import { isLoggedIn, checkAuth, getMe, SIGN_IN_REQUIRED_PATH, STORE_TERMS_PATH, START_TRIAL_PATH } from './api'
import { assistantAllowed, isAdminRole as isAdmin, isLinguistRole, isCustomerRole, isVendorOrg } from './lib/roles'
import { VendorOrgRoutes } from './components/layout/VendorOrgRoutes'
import { PortalRoutes } from './components/layout/PortalRoutes'
import PortalPage from './pages/portal/PortalPage'
import PortalSignInPage from './pages/PortalSignInPage'
import PortalSettingsPage from './pages/portal/PortalSettingsPage'
import PortalUnavailablePage from './pages/portal/PortalUnavailablePage'
import { API_PAGE_PATH, PORTAL_PATH, PORTAL_SETTINGS_PATH } from './lib/portal'
import { GET_STARTED_PATH } from './lib/get-started'
import { withReturnTo } from './lib/safe-redirect'

// anonymous: what a visitor without a session sees instead of the sign-in
// redirect.
function AuthGuard({ children, anonymous }: {
  children: (ctx: { role: string; isPlatformAdmin: boolean; isInstanceAdmin: boolean; impersonating: boolean; demo: boolean; vendor: boolean; assistant: boolean }) => React.ReactNode
  anonymous?: React.ReactNode
}) {
  const [status, setStatus] = useState<'checking' | 'ok' | 'no'>(
    isLoggedIn() ? 'ok' : 'checking'
  )
  const [role, setRole] = useState<string>('member')
  // Authenticated but no org selected → bounce to the org picker.
  const [needsOrg, setNeedsOrg] = useState(false)
  // Selected org is awaiting operator approval → awaiting-approval screen.
  const [orgPending, setOrgPending] = useState(false)
  // The org's sign-in rules refuse this session.
  const [signInRequired, setSignInRequired] = useState(false)
  // Platform operator → unlock the org console. Suppressed while
  // impersonating (operator "logged in as" an org).
  const [isPlatformAdmin, setIsPlatformAdmin] = useState(false)
  // May manage this server's Store connection (/me is_instance_admin).
  const [isInstanceAdmin, setIsInstanceAdmin] = useState(false)
  const [impersonating, setImpersonating] = useState(false)
  // The shared read-only demo organization (the Playground).
  const [demo, setDemo] = useState(false)
  // A vendor org: a few pages only (VendorOrgRoutes).
  const [vendor, setVendor] = useState(false)
  // False in a vendor org whose client switched its assistant off.
  const [assistant, setAssistant] = useState(true)
  // Gate rendering on the initial role fetch so routes/nav don't flash the
  // wrong view for a tick (e.g. a vendor briefly seeing the full nav + a
  // redirect, or an admin's hard-loaded /org/settings bouncing to "/"). Set true on
  // success OR after retries fail (fall back to the default 'member' role
  // rather than hang on the loading screen forever).
  const [roleLoaded, setRoleLoaded] = useState(false)

  useEffect(() => {
    if (status === 'checking') {
      checkAuth().then(ok => setStatus(ok ? 'ok' : 'no'))
    }
    if (status === 'ok') {
      // GetMe can fail on a network blip or a 401 race during
      // refresh. Log it and retry once after 1s; if both attempts fail, render
      // with the default role. checkAuth (above) decides whether the session
      // is valid — if it fails, status flips to 'no' and the user is redirected.
      //
      // Cancellation: useEffect cleanup flips `cancelled` so an in-flight
      // retry that resolves after unmount (logout, status change) won't
      // call setRole on a dead component or fire a wasted network request.
      let cancelled = false
      let retryHandle: ReturnType<typeof setTimeout> | undefined
      const fetchRole = (attempt: number) =>
        getMe()
          .then(u => {
            if (cancelled) return
            if (u.needs_org_selection) { setNeedsOrg(true); setRoleLoaded(true); return }
            // A disabled vendor membership is blocked like a pending org.
            if (u.org_pending || u.membership_disabled) { setOrgPending(true); setRoleLoaded(true); return }
            if (u.sign_in_required) { setSignInRequired(true); setRoleLoaded(true); return }
            setRole(u.role ?? 'member')
            if (!u.demo && !u.impersonating) rememberPortalSignIn(isCustomerRole(u.role))
            // Operator tooling is hidden while impersonating an org.
            setIsPlatformAdmin(!!u.is_platform_admin && !u.impersonating)
            setIsInstanceAdmin(!!u.is_instance_admin)
            setImpersonating(!!u.impersonating)
            setDemo(!!u.demo)
            setVendor(isVendorOrg(u))
            setAssistant(assistantAllowed(u))
            setRoleLoaded(true)
            // Advisory: the notice proxy rewrites identity from the session
            // cookie before anything reaches Honeybadger.
            // Cleared on logout.
            setErrtrackIdentity({
              id: u.id,
              tenant_id: u.tenant_id,
              role: u.role,
              impersonating: u.impersonating,
            })
          })
          .catch(err => {
            if (cancelled) return
            console.error('getMe failed (attempt', attempt, '):', err)
            if (attempt === 1) {
              retryHandle = setTimeout(() => {
                if (!cancelled) fetchRole(2)
              }, 1000)
            } else if (!cancelled) {
              // Both attempts failed — render with the default role rather than
              // stay stuck on the loading screen.
              setRoleLoaded(true)
            }
          })
      fetchRole(1)
      return () => {
        cancelled = true
        if (retryHandle) clearTimeout(retryHandle)
      }
    }
  }, [status])

  if (status === 'checking' || (status === 'ok' && !roleLoaded)) {
    return <div className="min-h-screen bg-background flex items-center justify-center">
      <LoadingPlaceholder continues />
    </div>
  }
  if (status === 'no') {
    return anonymous ?? <Navigate to={withReturnTo(signInPath())} replace />
  }
  if (needsOrg) {
    return <Navigate to={withReturnTo(SELECT_ORG_PATH)} replace />
  }
  if (orgPending) {
    return <Navigate to="/awaiting-approval" replace />
  }
  if (signInRequired) {
    return <Navigate to={SIGN_IN_REQUIRED_PATH} replace />
  }
  return (
    <DateTimeFormatScope>
      {() => children({ role, isPlatformAdmin, isInstanceAdmin, impersonating, demo, vendor, assistant })}
    </DateTimeFormatScope>
  )
}

function SignedInDocs({ title, banner, children }: { title: string; banner?: React.ReactNode; children: React.ReactNode }) {
  return (
    <DocsLayout signedIn banner={banner}>
      <ErrorBoundary title={title}><Suspense fallback={<LoadingPlaceholder continues />}>{children}</Suspense></ErrorBoundary>
    </DocsLayout>
  )
}

// Without a session, the help and the API docs are public; everything else
// signs in first. The docs host and the developer host (docs_host,
// developer_host in /api/config) are each one site, at the root; there is no
// session on them, since the session cookie belongs to the app's address.
function AnonymousRoutes() {
  const { data, isError } = useAppConfig()
  if (!data && !isError) return <LoadingPlaceholder continues />
  const docs = (atRoot: boolean) => (
    <ErrorBoundary title="Docs crashed"><Suspense fallback={<LoadingPlaceholder continues />}><PublicDocsPage atRoot={atRoot} /></Suspense></ErrorBoundary>
  )
  const apiDocs = (atRoot: boolean) => (
    <ErrorBoundary title="API docs crashed"><Suspense fallback={<LoadingPlaceholder continues />}><PublicApiDocsPage atRoot={atRoot} /></Suspense></ErrorBoundary>
  )
  if (data?.docs_host) return <Routes><Route path="*" element={docs(true)} /></Routes>
  if (data?.developer_host) return <Routes><Route path="*" element={apiDocs(true)} /></Routes>
  return (
    <Routes>
      <Route path="/docs/*" element={docs(false)} />
      <Route path="/api-docs/*" element={apiDocs(false)} />
      <Route path="*" element={<Navigate to={withReturnTo(signInPath())} replace />} />
    </Routes>
  )
}

export default function App() {
  return (
    // Root boundary: a render throw on ANY route shows the error panel
    // instead of a blank page, and reports to Honeybadger (lib/errtrack).
    <ErrorBoundary>
      <PortalHostGate><AppRoutes /></PortalHostGate>
    </ErrorBoundary>
  )
}

function AppRoutes() {
  // The Portal's own host: its sign-in page is the only one, and signed in
  // there is only the Portal.
  const portalHost = isPortalHost()
  const toPortalSignIn = <MovedRoute to={PORTAL_SIGN_IN_PATH} />
  return (
    <Routes>
      <Route path="/signin" element={portalHost ? toPortalSignIn : <LoginPage />} />
      <Route path="/create-account" element={portalHost ? toPortalSignIn : <LoginPage createAccount />} />
      {/* The translation portal's sign-in page, open to visitors: the rest of
          /portal is behind the sign-in below. The app's host has none when the
          Portal has a host of its own. */}
      <Route path={PORTAL_SIGN_IN_PATH} element={portalIsElsewhere() ? <MovedRoute to={SIGN_IN_PATH} /> : <PortalSignInPage />} />
      <Route path="/login" element={<MovedRoute to={SIGN_IN_PATH} />} />
      <Route path="/setup" element={portalHost ? toPortalSignIn : <SetupPage />} />
      <Route path="/login/two-step" element={<TwoStepLoginPage />} />
      <Route path="/invite/:token" element={<AcceptInvite />} />
      <Route path="/forgot-password" element={<ForgotPassword />} />
      <Route path="/reset-password/:token" element={<ResetPassword />} />
      <Route path="/confirm-email/:token" element={<ConfirmEmail />} />
      {/* Org picker: authenticated but pre-org-selection. Requires a
          valid token — listOrgs 401s to /signin if not — but is NOT behind the
          org-scoped AuthGuard. */}
      <Route path="/select-org" element={<OrgPicker />} />
      {/* A person with no organization: on the Portal's host its sign-in page
          lets them in or says why not. */}
      <Route path="/create-org" element={portalHost ? toPortalSignIn : <CreateOrgPage />} />
      {/* Awaiting-approval: a pending org's owner holds a valid token
          but the app is gated. Top-level like /select-org — not behind the
          org-scoped shell. */}
      <Route path="/awaiting-approval" element={<AwaitingApproval />} />
      <Route path="/sign-in-required" element={<SignInRequired />} />
      {/* "Try OpenLoc free and easy": an owner or admin starts the trial of a new
          organization (sent here by the two pages above), or one staff gave in
          the Store, for which they are sent here from the app
          (StartTrialRedirect), and to the Store Terms page below first while
          the organization has not accepted. */}
      {/* The trial starts on the app's host; on the Portal's, the waiting page says so. */}
      <Route path={START_TRIAL_PATH} element={portalHost ? <MovedRoute to="/awaiting-approval" /> : <StartTrial />} />
      <Route path="/start-trial" element={<MovedRoute to={START_TRIAL_PATH} />} />
      {/* An organization that has not accepted the Store Terms, until an
          owner or admin ticks them; request.ts sends every refused call here. */}
      <Route path={STORE_TERMS_PATH} element={<StoreTermsRequired />} />
      <Route
        path="/*"
        element={
          <AuthGuard anonymous={portalHost ? undefined : <AnonymousRoutes />}>
            {({ role, isPlatformAdmin, isInstanceAdmin, impersonating, demo, vendor, assistant }) => {
            const linguist = isLinguistRole(role)
            const noPortal = portalHost && (linguist || vendor)
            // Linguists land on and are confined to /tasks; the block redirects
            // any route they may not see. Since linguist is the only non-manager
            // role, this also gates the manager-only routes below.
            const linguistHome = '/tasks'
            const linguistBlock = (el: React.ReactNode) => (linguist ? <Navigate to={linguistHome} replace /> : el)
            // An address carrying a saved tour after "#" belongs to the demo:
            // outside it, go to the tour's entry address before any page renders.
            const hashTour = demo ? null : tourFromHash(window.location.hash)
            return (
            <>
            {!demo && !portalHost && <StartTrialRedirect />}
            {/* A link from an email that names its org enters it first; the pages wait, so no redirect drops the org. */}
            <OrgFromAddress>
            <Routes>
            {/* The docs and the API docs have their own frame, without the nav
                rail. Every role (no linguistBlock): the server filters pages
                per role, and any member may hold an access key. */}
            <Route path="/docs/*" element={<SignedInDocs title="Docs crashed"><DocsPage /></SignedInDocs>} />
            <Route path="/api-docs/*" element={<SignedInDocs title="API docs crashed" banner={<StoreDeveloperBanner />}><ApiDocsPage /></SignedInDocs>} />
            {/* The CAT editor's document preview in its own window: the whole
                window is the document, without the nav rail. Every role, as the
                editor; the server gates the job. */}
            <Route path="/projects/:projectId/jobs/:jobId/preview" element={translateOnly(role) ? <Navigate to={PORTAL_PATH} replace /> : <ErrorBoundary title="Document preview crashed"><PaletteProvider /><Suspense fallback={<LoadingPlaceholder continues message="Loading preview…" />}><DocumentPreviewPage /></Suspense></ErrorBoundary>} />
            {/* A customer has the portal's own shell; so does everyone who uses
                the Portal on its own host. */}
            <Route path="*" element={noPortal ? <PortalUnavailablePage /> : portalHost || isCustomerRole(role) ? (
              <PortalRoutes role={role} banners={<PortalBanners impersonating={impersonating} />} />
            ) : (
            <AppFrame banners={<AppBanners impersonating={impersonating} demo={demo} isInstanceAdmin={isInstanceAdmin} assistant={assistant} />}>
              <NavRail role={role} isPlatformAdmin={isPlatformAdmin} vendorOrg={vendor} />
              <div className="flex-1 flex flex-col min-w-0">
                {/* Top header: the org switcher on the left, page-level controls
                    (notifications, theme, account) on the right. */}
                <header className="relative isolate h-12 shrink-0 border-b border-gray-200 dark:border-gray-800 bg-card flex items-center justify-end gap-1 pl-2 pr-4">
                  <HeaderDecorations />
                  <div className="min-w-0">
                    <OrgSwitcher />
                  </div>
                  <HeaderIcons />
                  <NotificationBell />
                  <ThemeToggle />
                  <UserMenu role={role} />
                </header>
                <main className="flex-1 overflow-y-auto [scrollbar-gutter:stable] [--scroll-inset-top:--spacing(6)] pt-(--scroll-inset-top)">
                {hashTour ? <Navigate to={tourPath(hashTour.tour, hashTour.start)} replace /> : vendor ? <VendorOrgRoutes role={role} /> : (
                <Routes>
                  {/* A saved tour's entry address; it shows no organization's data. */}
                  <Route path="/tour/:name/:step?" element={<TourEntryPage />} />
                  {/* Tasks: every role. The linguist's home + a "my work" view. */}
                  <Route path="/tasks" element={<TasksPage />} />
                  {/* Notifications: every member, their own. */}
                  <Route path="/notifications" element={<NotificationsPage />} />
                  {/* Translate: every role but linguist (the page says so until the portal is set up). */}
                  <Route path="/portal" element={linguistBlock(<PortalPage />)} />
                  {/* The portal's settings: owner/admin only. */}
                  <Route path="/portal/settings" element={isAdmin(role) ? <PortalSettingsPage /> : <Navigate to="/" replace />} />
                  {/* Learn and About: every role; the server lists the tours per role. */}
                  <Route path="/learn" element={<LearnPage />} />
                  <Route path="/about" element={<AboutPage />} />
                  {/* Manager pages — linguists are redirected to their Tasks page.
                      (linguistBlock == manager-gate: linguist is the only non-manager role.) */}
                  <Route path="/" element={linguistBlock(<HomeRedirect />)} />
                  <Route path={GET_STARTED_PATH} element={linguistBlock(<GetStartedPage />)} />
                  <Route path="/get-started" element={<MovedRoute to={GET_STARTED_PATH} />} />
                  <Route path="/projects" element={linguistBlock(<ProjectList />)} />
                  <Route path="/projects/new" element={linguistBlock(<ProjectCreate />)} />
                  {/* One route per project tab (SubNav): the URL is the state,
                      so a deep link and back/forward work without extra wiring.
                      All five render the same page, which picks the panel from
                      the path — the shell (header, metadata, SubNav) is shared. */}
                  <Route path="/projects/:projectId" element={linguistBlock(<ProjectDetail />)} />
                  <Route path="/projects/:projectId/files" element={linguistBlock(<ProjectDetail />)} />
                  <Route path="/projects/:projectId/analyses" element={linguistBlock(<ProjectDetail />)} />
                  <Route path="/projects/:projectId/workflow" element={linguistBlock(<ProjectDetail />)} />
                  <Route path="/projects/:projectId/settings" element={linguistBlock(<ProjectDetail />)} />
                  <Route path="/projects/:projectId/history" element={linguistBlock(<ProjectDetail />)} />
                  {/* CAT editor: allowed for linguists (backend enforces they may
                      only open jobs assigned to them). */}
                  <Route path="/projects/:projectId/jobs/:jobId/edit" element={<EditorRoutePage kind="file" />} />
                  <Route path="/projects/:projectId/edit" element={<EditorRoutePage kind="scope" />} />
                  <Route path="/memories" element={linguistBlock(<TMList />)} />
                  <Route path="/memories/profiles" element={linguistBlock(<TMList />)} />
                  {/* Static segment before /memories/:tmId so a profile id is never read as a TM id. */}
                  <Route path="/memories/profiles/:profileId" element={linguistBlock(<TMProfileDetail />)} />
                  <Route path="/memories/:tmId" element={linguistBlock(<TMBrowser />)} />
                  <Route path="/terminology" element={linguistBlock(<TerminologyList />)} />
                  <Route path="/terminology/:terminologyId" element={linguistBlock(<TerminologyBrowser />)} />
                  {/* MT section: Routers | Engines | Prompts, one route per tab, like /ai.
                      /engines redirects to /mt/engines so existing links still land. */}
                  <Route path="/mt" element={linguistBlock(<MTRoutersPage />)} />
                  <Route path="/mt/engines" element={linguistBlock(<MTEnginesPage />)} />
                  <Route path="/mt/prompts" element={linguistBlock(<MTPromptsPage />)} />
                  <Route path="/mt/prompts/:promptId" element={linguistBlock(<PromptDetailPage purpose="mt" />)} />
                  <Route path="/mt/logs" element={linguistBlock(<MTCallsPage />)} />
                  <Route path="/engines" element={<Navigate to="/mt/engines" replace />} />
                  {/* AI section: Routers | Engines | Prompts, one route per tab. */}
                  <Route path="/ai" element={linguistBlock(<AIRoutersPage />)} />
                  <Route path="/ai/engines" element={linguistBlock(<AIEnginesPage />)} />
                  <Route path="/ai/engines/new" element={linguistBlock(<AIEnginesPage />)} />
                  <Route path="/ai/new" element={linguistBlock(<AIRoutersPage />)} />
                  <Route path="/ai/prompts" element={linguistBlock(<AIPromptsPage />)} />
                  <Route path="/ai/prompts/:promptId" element={linguistBlock(<PromptDetailPage purpose="qe_ape" />)} />
                  <Route path="/ai/logs" element={linguistBlock(<AICallsPage />)} />
                  <Route path="/templates" element={linguistBlock(<TemplateList />)} />
                  <Route path="/quality" element={linguistBlock(<QAProfilesPage />)} />
                  <Route path="/quality/:profileId" element={linguistBlock(<QAProfilePage />)} />
                  <Route path="/file-configurations" element={<Navigate to="/file-configurations/segmentation-profiles" replace />} />
                  <Route path="/file-configurations/segmentation-profiles" element={linguistBlock(<SegmentationProfilesPage />)} />
                  <Route path="/file-configurations/segmentation-profiles/new" element={linguistBlock(<SegmentationProfilePage />)} />
                  <Route path="/file-configurations/segmentation-profiles/:profileId" element={linguistBlock(<SegmentationProfilePage />)} />
                  <Route path="/file-configurations/filter-profiles" element={linguistBlock(<FilterProfilesPage />)} />
                  <Route path="/file-configurations/filter-profiles/new" element={linguistBlock(<FilterProfilePage />)} />
                  <Route path="/file-configurations/filter-profiles/:profileId" element={linguistBlock(<FilterProfilePage />)} />
                  <Route path="/labels" element={linguistBlock(<LabelsPage />)} />
                  {/* /customers redirects to /labels so an existing bookmark or link still lands. */}
                  <Route path="/customers" element={<Navigate to="/labels" replace />} />
                  <Route path="/integrations" element={linguistBlock(<IntegrationsPage />)} />
                  <Route path="/integrations/store" element={<Navigate to="/integrations" replace />} />
                  <Route path="/integrations/sign-in" element={linguistBlock(<ConnectorSignInPage />)} />
                  <Route path="/integrations/connections/new" element={linguistBlock(<NewConnectionPage />)} />
                  <Route path="/integrations/connections/:connectionId" element={linguistBlock(<ConnectionPage tab="settings" />)} />
                  <Route path="/integrations/connections/:connectionId/items" element={linguistBlock(<ConnectionPage tab="items" />)} />
                  <Route path="/integrations/connections/:connectionId/history" element={linguistBlock(<ConnectionPage tab="history" />)} />
                  <Route path="/integrations/:integrationId" element={linguistBlock(<IntegrationPage />)} />
                  {/* /dashboards lands on Pinned when the person has pinned
                      something, else on Organization dashboards. */}
                  <Route path="/dashboards" element={linguistBlock(<DashboardsLanding />)} />
                  <Route path="/dashboards/pinned" element={linguistBlock(<DashboardsPage />)} />
                  <Route path="/dashboards/pinned/:pinnedId" element={linguistBlock(<PinnedDashboardPage />)} />
                  <Route path="/dashboards/organization" element={linguistBlock(<DashboardsPage />)} />
                  <Route path="/dashboards/mine" element={linguistBlock(<DashboardsPage />)} />
                  <Route path="/dashboards/:dashboardId" element={linguistBlock(<DashboardPage />)} />
                  {/* One chart, full page — the unit people share by link. Same
                      gate as the dashboard it belongs to. */}
                  <Route path="/dashboards/:dashboardId/charts/:chartId" element={linguistBlock(<ChartPage />)} />
                  {/* NOT linguistBlock'd: a share token is the authorization,
                      so someone who cannot browse dashboards can still open a
                      chart that was sent to them. */}
                  <Route path="/shared/charts/:token" element={<SharedChartPage />} />
                  <Route path="/vendors" element={<Navigate to={ORG_VENDORS_LIST_PATH} replace />} />
                  <Route path="/templates/new" element={linguistBlock(<TemplateCreate />)} />
                  <Route path="/templates/:templateId" element={linguistBlock(<TemplateDetail />)} />
                  <Route path="/templates/:templateId/workflow" element={linguistBlock(<TemplateDetail />)} />
                  {/* Step + workflow libraries. A workflow is
                      edited in a dialog on the list; the old detail URL redirects. */}
                  <Route path="/workflows" element={linguistBlock(<WorkflowList />)} />
                  <Route path="/workflows/steps" element={linguistBlock(<StepLibrary />)} />
                  <Route path="/workflows/steps/new" element={linguistBlock(<StepLibrary />)} />
                  <Route path="/workflows/:workflowId" element={<WorkflowEditRedirect />} />
                  {/* Organization: owner/admin only. Vendors are invited on Members. */}
                  <Route path="/org" element={isAdmin(role) ? <Navigate to={ORG_TEAM_PATH} replace /> : <Navigate to="/" replace />} />
                  <Route path="/org/people" element={isAdmin(role) ? <PeoplePage /> : <Navigate to="/" replace />} />
                  <Route path="/org/people/team" element={isAdmin(role) ? <PeoplePage /> : <Navigate to="/" replace />} />
                  <Route path="/org/people/team/:userId" element={isAdmin(role) ? <MemberPage /> : <Navigate to="/" replace />} />
                  <Route path="/org/people/vendors" element={isAdmin(role) ? <PeoplePage /> : <Navigate to="/" replace />} />
                  <Route path="/org/people/vendors/:vendorId" element={isAdmin(role) ? <VendorOrgPage /> : <Navigate to="/" replace />} />
                  <Route path="/org/people/customers" element={isAdmin(role) ? <PeoplePage /> : <Navigate to="/" replace />} />
                  <Route path="/org/people/customers/domain" element={isAdmin(role) ? <CustomerDomainPage /> : <Navigate to="/" replace />} />
                  <Route path="/org/people/customers/:userId" element={isAdmin(role) ? <CustomerPage /> : <Navigate to="/" replace />} />
                  <Route path="/org/vendors" element={<Navigate to={ORG_VENDORS_LIST_PATH} replace />} />
                  <Route path="/org/settings" element={isAdmin(role) ? <OrgSettingsPage /> : <Navigate to="/" replace />} />
                  <Route path="/org/usage" element={isAdmin(role) ? <OrgUsagePage /> : <Navigate to="/" replace />} />
                  {/* An old link to the portal settings opens the Portal page's Settings tab. */}
                  <Route path="/org/portal" element={<Navigate to={PORTAL_SETTINGS_PATH} replace />} />
                  {/* MCP settings (connecting an AI tool) and API (access keys) are
                      per user, so every role has them. Hence no route gate. */}
                  <Route path="/mcp-settings" element={<MCPSettingsPage />} />
                  <Route path="/ai-settings" element={<Navigate to="/mcp-settings" replace />} />
                  <Route path="/api" element={<APIPage />} />
                  <Route path="/access-keys" element={<Navigate to={API_PAGE_PATH} replace />} />
                  <Route path="/ai-settings/store" element={<Navigate to="/integrations" replace />} />
                  <Route path="/settings" element={<SettingsPage />} />
                  {/* Platform operator org console. Client gate mirrors
                      the backend PLATFORM_ADMIN_EMAILS check. */}
                  <Route path="/platform/orgs" element={isPlatformAdmin ? <PlatformOrgs /> : <Navigate to="/projects" replace />} />
                  <Route path="/integrations-store" element={isInstanceAdmin || isAdmin(role) ? <IntegrationsStorePage /> : <Navigate to="/projects" replace />} />
                  <Route path="/integrations-store/coming-soon" element={isInstanceAdmin || isAdmin(role) ? <AppStoreComingSoonPage /> : <Navigate to="/projects" replace />} />
                  <Route path="/platform/app-store" element={<Navigate to="/integrations-store" replace />} />
                  {/* A platform admin's Reported issues: the support team's view on a server that offers it, else the way to the issue tracker. */}
                  <Route path="/platform/issues" element={<PlatformIssuesPage isPlatformAdmin={isPlatformAdmin} />} />
                  <Route path="/platform/issues/:issueId" element={<PlatformIssuesPage isPlatformAdmin={isPlatformAdmin} />} />
                  {/* Issues: every role files and follows their own, on the tracker's pages. */}
                  <Route path="/issues" element={<IssuesPage />} />
                  <Route path="/issues/:issueId" element={<IssuesPage />} />
                  {/* Component gallery — hidden (not in nav), reachable at /debug
                      in every build for tuning shared components against real
                      theme tokens. */}
                  {/* `/debug/*`: the gallery's SubNav demo links to a sibling path
                      that renders the gallery too, so the demo tabs are live. */}
                  <Route path="/debug/*" element={<Suspense fallback={<LoadingPlaceholder />}><DebugPage /></Suspense>} />
                  {/* Every organization's integration requests, live. No client
                      gate: the backend serves the feed to platform owners only
                      (or to everyone on a dev server), and the page says so
                      otherwise. Each org sees its own requests on /logs and the
                      AI and MT Logs tabs. */}
                  {/* The org's own integration requests, every kind. */}
                  <Route path="/logs" element={linguistBlock(<Suspense fallback={<LoadingPlaceholder />}><LLMCallsPage /></Suspense>)} />
                  {/* One of the org's requests, opened from a copied link. */}
                  <Route path="/logs/:callId" element={linguistBlock(<Suspense fallback={<LoadingPlaceholder />}><LLMCallPage /></Suspense>)} />
                  <Route path="/platform/logs" element={<Suspense fallback={<LoadingPlaceholder />}><LLMDebugPage /></Suspense>} />
                  {/* Older addresses still open the log pages: bookmarks and shared links use them. */}
                  <Route path="/debug/llm" element={<Navigate to="/platform/logs" replace />} />
                  <Route path="/llm-logs/*" element={<MovedRoute from="/llm-logs" to="/logs" />} />
                  <Route path="/llm-calls" element={<MovedRoute to="/logs" />} />
                  <Route path="/platform/llm-logs" element={<MovedRoute to="/platform/logs" />} />
                  <Route path="/platform/llm-calls" element={<MovedRoute to="/platform/logs" />} />
                  <Route path="/mt/calls" element={<MovedRoute to="/mt/logs" />} />
                  <Route path="/ai/calls" element={<MovedRoute to="/ai/logs" />} />
                </Routes>
                )}
                </main>
                {/* Built-in AI assistant. Inside the authed shell so
                    it exists on every page; fixed-position so it never affects
                    layout. */}
                {/* The demo organization is read-only and shared, so the
                    assistant (which writes conversations) does not run
                    there; it shows an example conversation instead. */}
                {/* Vendor orgs have no tours, and none has the assistant
                    once its client switched it off. */}
                {demo ? <ChatDemoPanel /> : assistant && <ChatPanel />}
                {!vendor && <TourFromURL />}
              </div>
            </AppFrame>
            )} />
            </Routes>
            </OrgFromAddress>
            </>
            )
            }}
          </AuthGuard>
        }
      />
    </Routes>
  )
}

// /workflows/:id → the list with that workflow's edit dialog open.
function WorkflowEditRedirect() {
  const { workflowId } = useParams<{ workflowId: string }>()
  return <Navigate to={`/workflows?edit=${workflowId ?? ''}`} replace />
}
