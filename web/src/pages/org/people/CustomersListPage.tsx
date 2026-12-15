import { useMemo, type ReactNode } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Mail, ShieldCheck, UserGroup } from 'lucide-react'
import { getOrgSettings, listMembersPage, type MemberFilters, type MemberPageItem, type OrgSettings } from '@/api'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { ClearFiltersButton, NameCell, PagedTable } from '@/components/list'
import { Input } from '@/components/ui/input'
import { Chip } from '@/components/ui/chip'
import { DotSeparator } from '@/components/ui/dot-separator'
import { Button } from '@/components/ui/button'
import { MemberStateChip, STEP_TYPE_PRESETS } from '@/components/ui/chip-presets'
import { useDebouncedUrlParam } from '@/hooks/useDebouncedUrlParam'
import { usePagedQuery } from '@/hooks/usePagedQuery'
import { useUrlParamSetters } from '@/hooks/useUrlParamSetters'
import { formatDate } from '@/lib/datetime-format'
import { queryKeys } from '@/lib/query-keys'
import { InviteDialog } from '../InviteDialog'
import { MembersSummary } from '../MembersCard'
import { ORG_CUSTOMER_DOMAIN_PATH, orgCustomerPath } from '../org-paths'
import { PeopleStatusFilterChip, parsePeopleStatus } from './PeopleStatusFilter'
import { PeopleInvites } from './PeopleInvites'
import { PortalRightsIcon, effectivePortalHuman } from './PortalRightsIcon'
import { CUSTOMER_KEYS, PeopleKeysContext } from './people-keys'
import { usePeopleNav } from './people-nav'

/** The Customers list's page number; a filter change goes back to page 1. */
const PAGE_KEY = CUSTOMER_KEYS.page

/** Every customer: the card's count. */
const CUSTOMERS: MemberFilters = { group: 'customer' }

/** Every customer who joined through the email domain: the domain row's count. */
export const DOMAIN_JOINED_FILTERS: MemberFilters = { group: 'customer', joined_via: 'domain' }

/** How a customer joined, as words. */
const JOINED_VIA_LABELS: Record<NonNullable<MemberPageItem['joined_via']>, string> = {
  invite: 'Invitation',
  domain: 'Email domain',
}

/** The first column: the name links to the customer's page, the email under it. */
function CustomerNameCell({ to, member }: { to: string; member: MemberPageItem }) {
  return (
    <NameCell
      // The row opens the same page; the link is the keyboard's way in.
      name={<Link to={to} onClick={e => e.stopPropagation()}>{member.name}</Link>}
      sub={member.email}
      chip={member.disabled_at ? <MemberStateChip reason={member.disabled_reason} /> : undefined}
    />
  )
}

/** Whether people can join through the domain, and how many did. */
function DomainJoinedCount({ open }: { open: boolean }) {
  const { data } = useQuery({
    queryKey: queryKeys.members.count(DOMAIN_JOINED_FILTERS),
    queryFn: () => listMembersPage(DOMAIN_JOINED_FILTERS, 0, 1),
  })
  return (
    <span data-testid="customer-domain-joined">
      {open ? 'On' : 'Off'}
      {data?.total != null && <><DotSeparator />{data.total} joined</>}
    </span>
  )
}

/** One line of the defaults card: what it is, a note under it, its value on the right. */
function DefaultsRow({ label, note, value, testId }: { label: string; note: string; value: ReactNode; testId: string }) {
  return (
    <div className="flex items-center justify-between gap-4 px-4 py-3" data-testid={testId}>
      <div className="min-w-0">
        <div className="text-sm font-medium text-gray-900 dark:text-gray-100">{label}</div>
        <div className="text-xs text-gray-500 dark:text-gray-400">{note}</div>
      </div>
      <div className="shrink-0 text-sm text-gray-700 dark:text-gray-300">{value}</div>
    </div>
  )
}

/**
 * Above the list: the customer defaults in one card, who may join through the
 * email domain and what a customer set to Default may use in the portal. Change defaults
 * opens the domain's window, where both are set.
 */
function CustomerDefaultsCard({ settings }: { settings: OrgSettings & { domain: string } }) {
  const { href } = usePeopleNav()
  const HumanIcon = settings.domain_portal_human ? STEP_TYPE_PRESETS.human.Icon : STEP_TYPE_PRESETS.ai.Icon
  return (
    <div className="border-b px-4 py-3">
      <SettingsCard
        title="Customer defaults"
        id="customer-defaults"
        icon={<ShieldCheck />}
        action={<Button variant="outline" size="sm" nativeButton={false} render={<Link to={href(ORG_CUSTOMER_DOMAIN_PATH)} />} data-testid="customer-defaults-change">Change defaults</Button>}
        flush
        data-testid="customer-defaults"
      >
        <div className="divide-y divide-border">
          <DefaultsRow
            label={`Join through @${settings.domain}`}
            note="Anyone with that email address can sign up as a customer"
            value={<DomainJoinedCount open={settings.open_registration} />}
            testId="customer-defaults-domain"
          />
          <DefaultsRow
            label="Human translation in the portal"
            note="For every customer set to Default"
            value={(
              <span className="inline-flex items-center gap-1.5">
                <HumanIcon className="size-4 text-muted-foreground" aria-hidden />
                {settings.domain_portal_human ? 'Yes' : 'No, AI only'}
              </span>
            )}
            testId="customer-defaults-rights"
          />
        </div>
      </SettingsCard>
    </div>
  )
}

function customerColumns(settings: OrgSettings | undefined, href: (path: string) => string): ColumnDef<MemberPageItem>[] {
  return [
    {
      id: 'customer',
      header: 'Customer',
      cell: ({ row: { original: m } }) => <CustomerNameCell to={href(orgCustomerPath(m.id))} member={m} />,
    },
    {
      id: 'rights',
      header: 'Human translation',
      size: 180,
      // Yes or No; a customer set to Default is marked so.
      cell: ({ row: { original: m } }) => (
        <span className="inline-flex items-center gap-2">
          <PortalRightsIcon human={effectivePortalHuman(m, settings)} withText testId={`customer-rights-${m.id}`} />
          {m.portal_human == null && settings?.domain && (
            <Chip size="small" data-testid={`customer-rights-default-${m.id}`}>Default</Chip>
          )}
        </span>
      ),
    },
    {
      id: 'joined',
      header: 'Joined',
      size: 200,
      cell: ({ row: { original: m } }) => (
        <span className="text-xs text-gray-500 dark:text-gray-400">
          {m.joined_via && <>{JOINED_VIA_LABELS[m.joined_via]}<DotSeparator /></>}{formatDate(m.created_at)}
        </span>
      ),
    },
  ]
}

/** The customers view: the defaults card, when the org has a domain, then the people. */
function CustomersTable({ q }: { q?: string }) {
  const { href, go } = usePeopleNav()
  const settingsQuery = useQuery({ queryKey: queryKeys.orgSettings.general, queryFn: getOrgSettings })
  const settings = settingsQuery.data
  const filters = useMemo<MemberFilters>(() => (q ? { group: 'customer', q } : { group: 'customer' }), [q])
  const paged = usePagedQuery<MemberPageItem>({
    pageKey: PAGE_KEY,
    queryKey: page => queryKeys.members.page(filters, page),
    queryFn: (offset, limit) => listMembersPage(filters, offset, limit),
  })
  const columns = useMemo(() => customerColumns(settings, href), [settings, href])

  return (
    <>
      {settings?.domain && <CustomerDefaultsCard settings={{ ...settings, domain: settings.domain }} />}
      <PagedTable
        paged={paged}
        what="customers"
        emptyMessage={q ? 'No customers match this search.' : 'No customers yet.'}
        columns={columns}
        onRowClick={m => go(orgCustomerPath(m.id))}
        rowTestId={m => `customer-row-${m.id}`}
        rowClassName="cursor-pointer"
        testId="customers-pages"
      />
    </>
  )
}

/**
 * People > Customers (owner/admin): the customer defaults in one card, then
 * every customer, each with whether they may use
 * human translation. A row opens the customer's page. The status filter switches to the
 * pending or accepted invitations.
 */
export function CustomersCard() {
  const [params] = useSearchParams()
  const status = parsePeopleStatus(params, CUSTOMER_KEYS.status)
  const q = params.get(CUSTOMER_KEYS.q)?.trim() || undefined
  const queryClient = useQueryClient()
  const { clearParams } = useUrlParamSetters()
  const [search, setSearch] = useDebouncedUrlParam(CUSTOMER_KEYS.q, 300, [PAGE_KEY])
  const activeCount = (q ? 1 : 0) + (status !== 'members' ? 1 : 0)

  return (
    <PeopleKeysContext.Provider value={CUSTOMER_KEYS}>
      <SettingsCard
        title="Customers"
        icon={<UserGroup />}
        summary={status === 'members' ? <MembersSummary group={CUSTOMERS} noun="customer" testId="customers-total" /> : undefined}
        id="customers"
        flush
        action={
          <InviteDialog
            title="Invite customer"
            description="The customer gets an email with a link to join. Customers use the translation portal and see their own projects under Projects."
            icon={<Mail />}
            roles={['customer']}
            placeholder="customer@example.com"
            testIdPrefix="customer-invite"
            guide="org.customer_invite"
            onInvited={() => void queryClient.invalidateQueries({ queryKey: queryKeys.invites.all })}
          />
        }
        toolbar={
          <div className="flex flex-1 flex-wrap items-center gap-2" data-testid="customer-filter-bar">
            <Input
              placeholder="Search name or email..."
              value={search}
              onChange={e => setSearch(e.target.value)}
              className="max-w-xs text-sm"
              data-testid="customer-search"
            />
            <PeopleStatusFilterChip status={status} membersLabel="Customers" />
            <ClearFiltersButton count={activeCount} onClear={() => clearParams([CUSTOMER_KEYS.q, CUSTOMER_KEYS.status, PAGE_KEY])} testId="customer-filter-clear" />
          </div>
        }
        data-guide="org.customers"
      >
        {status === 'members' ? <CustomersTable q={q} /> : <PeopleInvites group="customer" status={status} />}
      </SettingsCard>
    </PeopleKeysContext.Provider>
  )
}
