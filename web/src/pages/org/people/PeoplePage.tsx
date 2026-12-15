import { useRef, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getMe } from '@/api'
import { Dialog, DialogContent, DialogFooter, DialogTitle } from '@/components/ui/dialog'
import { TruncatedText } from '@/components/ui/truncated-text'
import { queryKeys } from '@/lib/query-keys'
import { isVendorOrg } from '@/lib/roles'
import { OrgPageFrame } from '../OrgPageFrame'
import { ORG_PEOPLE_PATH } from '../org-paths'
import { usePeopleNav } from './people-nav'
import { TeamCard } from './TeamPage'
import { VendorsCard } from './VendorsPage'
import { CustomersCard } from './CustomersListPage'

/**
 * The People tab (owner/admin): the Team, Vendors and Customers lists on one
 * page. A vendor org has only its team.
 */
export default function PeoplePage({ children }: { children?: ReactNode }) {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  return (
    <OrgPageFrame>
      <TeamCard />
      {me && !isVendorOrg(me) && (
        <>
          <VendorsCard />
          <CustomersCard />
        </>
      )}
      {children}
    </OrgPageFrame>
  )
}

/**
 * One person, vendor or the email domain, in a dialog over the People page:
 * its name as the title with an optional chip after it, the body scrolling
 * under it, and the actions in a footer that stays in view. Closing it goes
 * back to the People page, its lists as they were; while `saving`, it cannot
 * be closed.
 */
export function PersonDialog({ title, trailing, actions, saving = false, children }: {
  title: ReactNode
  trailing?: ReactNode
  actions?: ReactNode
  saving?: boolean
  children: ReactNode
}) {
  const { go } = usePeopleNav()
  const popupRef = useRef<HTMLDivElement>(null)
  return (
    <PeoplePage>
      <Dialog open keepOpen={saving} onOpenChange={open => { if (!open) go(ORG_PEOPLE_PATH) }}>
        {/* Opening focuses the window itself, not the title (which would underline it). */}
        <DialogContent ref={popupRef} initialFocus={popupRef} className="max-h-[85vh] grid-rows-[auto_minmax(0,1fr)_auto] sm:max-w-3xl">
          {/* pr-8 keeps the title clear of the close button. */}
          <div className="flex min-w-0 items-center gap-2 pr-8">
            <DialogTitle className="flex min-w-0 text-lg font-normal">
              <TruncatedText focusable>{title}</TruncatedText>
            </DialogTitle>
            {trailing}
          </div>
          <div className="min-h-0 overflow-y-auto">{children}</div>
          {actions && <DialogFooter>{actions}</DialogFooter>}
        </DialogContent>
      </Dialog>
    </PeoplePage>
  )
}
