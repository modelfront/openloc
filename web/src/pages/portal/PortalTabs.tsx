import { SubNav, type SubNavItem } from '@/components/layout/SubNav'
import { PORTAL_PATH, PORTAL_SETTINGS_PATH } from '@/lib/portal'
import { isPortalHost } from '@/lib/portal-host'
import { isAdminRole } from '@/lib/roles'

const TABS: SubNavItem[] = [
  { to: PORTAL_PATH, label: 'Translate', end: true },
  { to: PORTAL_SETTINGS_PATH, label: 'Settings' },
]

/**
 * The Portal page's tab row, under its header: Translate, and the setups on
 * Settings. Only owners and admins may change the settings (App.tsx guards the
 * route), so everyone else gets no tab row: one tab would be a row with no
 * choice. The Portal's own host has no Settings, so no tab row either.
 */
export function PortalTabs({ role }: { role?: string }) {
  if (!isAdminRole(role) || isPortalHost()) return null
  return <SubNav className="mb-4" items={TABS} dataGuide="portal.tabs" />
}
