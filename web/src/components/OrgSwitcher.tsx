import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ArrowLeft, Building2, Check, ChevronDown, FlaskConical } from 'lucide-react'
import { getMe, listOrgs, selectOrg } from '../api'
import { loadInOrg } from '@/lib/load-in-org'
import { demoLeaveLabel, goToDemo, leavePlayground } from '../lib/demo'
import { isPortalHost } from '../lib/portal-host'
import { queryKeys } from '../lib/query-keys'
import { useAppConfig } from '../pages/docs/DocsHost'
import { headerControlHover } from './layout/header-styles'
import { VendorOrgChip } from './ui/chip-presets'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from './ui/dropdown-menu'

// Workspace switcher: the current org's name, at the left end of the
// top header. Hovering it reveals the identity's orgs; the current one is
// checkmarked. The shared demo organization (the Playground) is the last
// entry while the server has it on, except on the Portal's own host, which
// shows none of what it demonstrates. An org's test organization is switched in
// the account menu (UserMenu); in it, the trigger reads "<org> test" and the
// menu checkmarks the org it belongs to. Inside the Playground the menu holds
// only the way back, as the banner does. Base UI's Menu has no built-in open-on-hover, so
// we drive its controlled open state from mouse move/leave with a short close
// delay that bridges the gap between the trigger and the popup. The trigger
// opens on `mousemove`, not `mouseenter`: when the nav rail collapses, the
// header slides under a still cursor and the browser fires `mouseenter` alone.
export function OrgSwitcher() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const inDemo = !!me?.demo
  // A Playground visitor may not list orgs; the menu offers the way back instead.
  const { data: orgs } = useQuery({ queryKey: queryKeys.auth.orgs, queryFn: listOrgs, enabled: !!me && !inDemo })
  const playground = !!useAppConfig().data?.playground && !isPortalHost()
  const currentId = me?.tenant_id

  const [open, setOpen] = useState(false)
  const closeTimer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const cancelClose = () => {
    if (closeTimer.current) clearTimeout(closeTimer.current)
    closeTimer.current = null
  }
  // Whether the open menu came from the hover. A click always follows the
  // pointer onto the trigger, so a press on a hover-opened trigger keeps the
  // menu open instead of toggling it shut.
  const hoverOpened = useRef(false)
  const openNow = () => { cancelClose(); hoverOpened.current = true; setOpen(true) }
  const closeSoon = () => { cancelClose(); closeTimer.current = setTimeout(() => setOpen(false), 120) }
  const onOpenChange = (next: boolean, details: { reason: string }) => {
    if (!next && details.reason === 'trigger-press' && hoverOpened.current) return
    hoverOpened.current = false
    setOpen(next)
  }
  useEffect(() => cancelClose, [])

  const switchOrg = async (tenantId: number) => {
    if (tenantId === currentId) return
    await selectOrg(tenantId)
    loadInOrg('/')
  }

  const name = me?.tenant_name ?? ''
  const inTest = me?.test_of != null
  const label = 'flex max-md:min-w-0 max-md:max-w-full items-center gap-2 px-2 py-1.5 rounded-md text-sm text-gray-600 dark:text-gray-400 select-none'
  // In a test organization the flask, as in its banner and the account menu.
  const OrgIcon = inTest ? FlaskConical : Building2
  const content = (
    <>
      <OrgIcon className="w-4 h-4 shrink-0" />
      {/* In a test organization: "<org> test", plain, so the name keeps its
          place and the banner carries the warning. From md up only the name
          shortens and "test" stays; on a phone the two shorten as one text, so
          the name keeps a few letters. */}
      <span className="max-md:min-w-0 max-md:truncate md:flex md:gap-1">
        <span className="md:max-w-[12rem] md:truncate">{name}</span>
        {inTest && <span className="md:shrink-0"> test</span>}
      </span>
      {me?.tenant_kind === 'vendor' && <VendorOrgChip />}
    </>
  )

  // No orgs to offer (loading, or somehow none) → plain name, no menu.
  if (!inDemo && (!orgs || orgs.length === 0)) {
    return <span className={label}>{content}</span>
  }

  return (
    <DropdownMenu open={open} onOpenChange={onOpenChange}>
      <DropdownMenuTrigger
        onMouseMove={openNow}
        onMouseLeave={closeSoon}
        aria-label={`${name}${inTest ? ' test' : ''} — switch organization`}
        className={`${label} outline-hidden cursor-pointer ${headerControlHover}`}
      >
        {content}
        <ChevronDown className="w-3.5 h-3.5 shrink-0" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" onMouseEnter={openNow} onMouseLeave={closeSoon}>
        {inDemo && (
          <DropdownMenuItem onClick={leavePlayground} className="flex items-center gap-2" data-testid="org-switcher-leave-demo">
            <ArrowLeft className="w-4 h-4" />
            <span className="flex-1">{demoLeaveLabel(me)}</span>
          </DropdownMenuItem>
        )}
        {orgs?.map(org => (
          <DropdownMenuItem key={org.tenant_id} onClick={() => switchOrg(org.tenant_id)} className="flex items-center gap-2">
            <Building2 className="w-4 h-4" />
            <span className="flex-1">{org.tenant_name}</span>
            {org.tenant_kind === 'vendor' && <VendorOrgChip />}
            {org.tenant_id === (me?.test_of ?? currentId) && <Check className="w-4 h-4 text-gray-500" />}
          </DropdownMenuItem>
        ))}
        {playground && !inDemo && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              onClick={() => { goToDemo().catch((err: Error) => toast.error(`Could not open the demo: ${err.message}`)) }}
              className="flex items-center gap-2"
              data-testid="org-switcher-demo"
            >
              <FlaskConical className="w-4 h-4" />
              <span className="flex-1">Playground</span>
            </DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
