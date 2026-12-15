import type { ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { SectionPageFrame } from '@/components/layout/SectionPageFrame'
import type { SubNavItem } from '@/components/layout/SubNav'
import { getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { isVendorOrg } from '@/lib/roles'
import { ORG_PEOPLE_PATH, ORG_SETTINGS_PATH, ORG_USAGE_PATH } from './org-paths'

const TABS: SubNavItem[] = [
  // Active on every People list and person page under /org/people.
  { to: ORG_PEOPLE_PATH, label: 'People' },
  { to: ORG_SETTINGS_PATH, label: 'Settings' },
  { to: ORG_USAGE_PATH, label: 'Usage' },
]

/**
 * The Organization page: a header and one tab per route. Owner/admin only:
 * the routes in App.tsx send everyone else away. A vendor org has only its
 * team, so it gets no tab row, and the header names its client.
 */
export function OrgPageFrame({ children }: { children: ReactNode }) {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const vendor = isVendorOrg(me)
  return (
    <SectionPageFrame
      title="Organization"
      subtitle={vendor && me?.client_org_name ? `Vendor for ${me.client_org_name}` : undefined}
      tabs={vendor ? undefined : TABS}
      dataGuide="org.tabs"
    >
      {/* The tab's sections, a fixed gap apart. */}
      <div className="space-y-5">{children}</div>
    </SectionPageFrame>
  )
}
