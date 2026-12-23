import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import {
  Settings, LogOut, ChevronDown, Building2, BookOpen, Code, GraduationCap, Bug, Inbox, Activity, Store, Info, Rocket, Factory, FlaskConical, type LucideIcon,
} from 'lucide-react'
import { logout, getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import { isAdminRole as isAdmin, isManagerRole, isCustomerRole, isVendorOrg } from '@/lib/roles'
import { isPortalHost } from '@/lib/portal-host'
import { useStartSavedTour } from '@/lib/playbooks'
import { GET_STARTED_PATH, guideLeft, hasGuide } from '@/lib/get-started'
import { useGetStarted, useGetStartedActions } from '@/hooks/useGetStarted'
import { useTestOrg } from '@/hooks/useTestOrg'
import { useCanReportIssues } from '@/hooks/useCanReportIssues'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'
import { ORG_MEMBERS_PATH } from '@/pages/org/org-paths'
import { ReportIssueDialog } from '@/components/issues/ReportIssueDialog'
import {
  DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuRadioGroup, DropdownMenuRadioItem, DropdownMenuSeparator, DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { McpIcon } from '@/components/ai/McpIcon'
import { headerControlHover } from './header-styles'

// The org rows under the email: the org, and its test organization. The one
// the session is in is drawn active, as the left nav draws the current page.
// Beside a test organization, the org is prod: the icons of TestOrgBanner.
const ORG_ROW = 'gap-1.5 py-1 pr-2 text-xs'
const orgTone = (active: boolean) =>
  active ? 'font-medium text-gray-900 dark:text-gray-100' : 'text-gray-500 dark:text-gray-400'
const orgLine = (Icon: LucideIcon, name: string, active: boolean) => (
  <>
    <Icon className={cn('w-3.5 h-3.5 shrink-0', !active && 'text-gray-400')} />
    <span className="truncate">{name}</span>
  </>
)

// Account dropdown in the top header. The trigger shows the signed-in user's
// name; opening it reveals the current org (workspace) + email, the switch to
// the org's test organization, then the menu items. Settings, Organization, MCP settings, Logs, Docs, Developers and About live only here,
// not in the left nav; the API page (access keys) is in the left nav. Reuses the cached /me query (same key as OrgSwitcher etc.), so it's
// free. Reported issues opens the issue tracker's pages for the org.
export function UserMenu({ role = 'member' }: { role?: string }) {
  const navigate = useNavigate()
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const { data: config } = useAppConfig()
  const { tours } = useStartSavedTour()
  const [reporting, setReporting] = useState(false)
  const { data: getStarted } = useGetStarted()
  const { hide: setGetStartedHidden } = useGetStartedActions()
  const testOrg = useTestOrg()
  const canReport = useCanReportIssues()
  const customer = isCustomerRole(role)
  // The Portal's own host has no page of the team's app to lead to.
  const teamPages = !isPortalHost()
  // A platform admin of a server that offers it opens the support team's
  // view. Its page is in the main app only: a vendor org and the customer
  // portal have no /platform pages.
  const teamView = teamPages && !!config?.issues_team && !!me?.is_platform_admin && !customer && !isVendorOrg(me)
  const issuesPath = teamView ? '/platform/issues' : '/issues'

  return (
    <>
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={me?.name ? `${me.name} — account menu` : 'Account menu'}
        className={`flex items-center gap-1 px-2 py-1.5 rounded-md text-sm text-gray-600 dark:text-gray-400 ${headerControlHover}`}
      >
        <span className="max-w-[12rem] truncate">{me?.name ?? 'Account'}</span>
        <ChevronDown className="w-3.5 h-3.5 shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <div className={testOrg.available ? 'px-2 pt-1.5 pb-0.5' : 'px-2 py-1.5'}>
          <p className="text-sm font-medium text-gray-900 dark:text-gray-100 truncate">{me?.name ?? '—'}</p>
          {me?.email && (
            <p className="text-xs text-gray-500 dark:text-gray-400 truncate">{me.email}</p>
          )}
          {!testOrg.available && (
            <p className={cn('flex items-center gap-1.5 text-xs truncate mt-1.5', orgTone(true))}>{orgLine(Building2, me?.tenant_name ?? '—', true)}</p>
          )}
        </div>
        {/* An org with a test organization: the two are one pick-one list,
            open to every member; the tick marks the one the session is in,
            and picking the other goes there. */}
        {testOrg.available && (
          <DropdownMenuRadioGroup
            value={testOrg.inTest ? 'test' : 'org'}
            onValueChange={v => { if ((v === 'test') !== testOrg.inTest) testOrg.toggle() }}
          >
            <DropdownMenuRadioItem value="org" className={cn(ORG_ROW, orgTone(!testOrg.inTest))} data-testid="user-menu-org">
              {orgLine(Factory, testOrg.orgName, !testOrg.inTest)}
            </DropdownMenuRadioItem>
            <DropdownMenuRadioItem value="test" className={cn(ORG_ROW, orgTone(testOrg.inTest))} data-testid="user-menu-test-org">
              {orgLine(FlaskConical, `${testOrg.orgName} test`, testOrg.inTest)}
            </DropdownMenuRadioItem>
          </DropdownMenuRadioGroup>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => navigate('/settings')}>
          <Settings className="w-4 h-4" />
          Settings
        </DropdownMenuItem>
        {/* MCP settings (connecting an AI tool) is open to every role, a
            customer's for the portal's AI chat. Organization settings is
            owner/admin only. */}
        {teamPages && isAdmin(role) && (
          <DropdownMenuItem onClick={() => navigate(ORG_MEMBERS_PATH)}>
            <Building2 className="w-4 h-4" />
            Organization settings
          </DropdownMenuItem>
        )}
        {/* The store connection (instance admins: platform admins, or an org
            owner on a server without platform admins) and the org's allowed
            integrations (owner/admin). Not in a vendor org, which has no
            store page. */}
        {teamPages && !customer && !isVendorOrg(me) && (me?.is_instance_admin || isAdmin(role)) && (
          <DropdownMenuItem onClick={() => navigate('/integrations-store')} data-testid="user-menu-integrations-store">
            <Store className="w-4 h-4" />
            Store settings
          </DropdownMenuItem>
        )}
        <DropdownMenuItem onClick={() => navigate('/mcp-settings')} data-testid="user-menu-mcp-settings">
          <McpIcon />
          MCP settings
        </DropdownMenuItem>
        {/* The org's own request log: managers and up, only when the server
            keeps a log. */}
        {teamPages && isManagerRole(role) && !isVendorOrg(me) && config?.llm_log && (
          <DropdownMenuItem onClick={() => navigate('/logs')} data-testid="user-menu-llm-calls">
            <Activity className="w-4 h-4" />
            Logs
          </DropdownMenuItem>
        )}
        <DropdownMenuSeparator />
        {/* Opens the Start page for everyone who has the guide,
            also once setup is finished. While a step is left, it brings a
            hidden guide back. */}
        {teamPages && hasGuide(getStarted) && (
          <DropdownMenuItem
            onClick={() => {
              if (getStarted.hidden && guideLeft(getStarted)) setGetStartedHidden.mutate(false)
              navigate(GET_STARTED_PATH)
            }}
            data-testid="user-menu-get-started"
          >
            <Rocket className="w-4 h-4" />
            Start
          </DropdownMenuItem>
        )}
        {/* Learn is open to every role and lists the tours the role may take;
            it is hidden when there are none (the Playground is off, or a
            vendor org). */}
        {teamPages && tours.length > 0 && (
          <DropdownMenuItem onClick={() => navigate('/learn')} data-testid="user-menu-learn">
            <GraduationCap className="w-4 h-4" />
            Learn
          </DropdownMenuItem>
        )}
        {/* Docs is open to every role; the server trims the page tree per role.
            Both open in a new tab, on their own address when they have one
            (siteLink), so the app stays where it was. */}
        <DropdownMenuItem onClick={() => window.open(siteLink(config, '/docs'), '_blank', 'noopener')}>
          <BookOpen className="w-4 h-4" />
          Docs
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => window.open(siteLink(config, '/api-docs'), '_blank', 'noopener')} data-testid="user-menu-developers">
          <Code className="w-4 h-4" />
          Developers
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => navigate('/about')} data-testid="user-menu-about">
          <Info className="w-4 h-4" />
          About
        </DropdownMenuItem>
        {canReport && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={() => setReporting(true)} data-testid="user-menu-report-issue">
              <Bug className="w-4 h-4" />
              Report an issue
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => navigate(issuesPath)}
              data-testid="user-menu-reported-issues">
              <Inbox className="w-4 h-4" />
              Reported issues
            </DropdownMenuItem>
          </>
        )}
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => logout()} className="text-red-600 dark:text-red-400">
          <LogOut className="w-4 h-4" />
          Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
    {/* Outside the menu, which unmounts its content on close. */}
    {canReport && <ReportIssueDialog open={reporting} onClose={() => setReporting(false)} />}
    </>
  )
}
