import { useMemo, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { AtSign, ShieldCheck, Users } from 'lucide-react'
import { getOrgSettings, listMembersPage, updateOrgSettings, type MemberPageItem, type OrgSettings } from '@/api'
import { EmptyState } from '@/components/layout/EmptyState'
import { QueryBoundary } from '@/components/layout/QueryBoundary'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { NameCell, PagedTable } from '@/components/list'
import { Button, NOTHING_CHANGED_REASON } from '@/components/ui/button'
import { ChoiceToggle } from '@/components/ui/choice-toggle'
import { Switch } from '@/components/ui/switch'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { usePagedQuery } from '@/hooks/usePagedQuery'
import { formatDate } from '@/lib/datetime-format'
import { count } from '@/lib/plural'
import { queryKeys } from '@/lib/query-keys'
import { PersonDialog } from './PeoplePage'
import { DOMAIN_JOINED_PAGE_KEY } from './people-keys'
import { usePeopleNav } from './people-nav'
import { portalSignInUrl } from '@/lib/portal-host'
import { ORG_CUSTOMERS_PATH, orgCustomerPath } from '../org-paths'
import { PortalRightsIcon, effectivePortalHuman } from './PortalRightsIcon'
import { PortalRightsRows } from './PortalRightsRows'
import { DOMAIN_JOINED_FILTERS } from './CustomersListPage'

/** What the window's Save sends: who may join, and what they may use. */
type DomainDraft = Pick<OrgSettings, 'open_registration' | 'domain_portal_human'>

/** The domain's toast after a save: a full sentence for each field that changed. */
function savedMessage(saved: OrgSettings, change: Partial<DomainDraft>): string {
  return [
    change.open_registration != null && (saved.open_registration
      ? `Portal sign-up is on for @${saved.domain}.`
      : `Portal sign-up is off for @${saved.domain}. Customers who joined keep their access.`),
    change.domain_portal_human != null && (saved.domain_portal_human
      ? `Customers set to Default can order human translation too.`
      : `Customers set to Default can order AI translation only.`),
  ].filter(Boolean).join(' ')
}

/**
 * Who joins through the domain, and the default portal rights: what every
 * customer set to Default may use, wherever their address is.
 */
function DomainSettingsCards({ settings, domain: name, draft, onChange }: {
  settings: OrgSettings
  domain: string
  draft: DomainDraft
  onChange: (change: Partial<DomainDraft>) => void
}) {
  const domain = `@${name}`
  return (
    <>
      <SettingsCard title="Portal sign-up" icon={<AtSign />} summary={settings.open_registration ? 'On' : 'Off'}>
        <label className="flex cursor-pointer items-center gap-3">
          <Switch
            checked={draft.open_registration}
            onCheckedChange={on => onChange({ open_registration: on })}
            aria-label={`Anyone at ${domain} can sign up on the Portal`}
            data-testid="customer-domain-open"
          />
          <div>
            <span className="text-sm font-medium text-gray-900 dark:text-gray-100">Anyone at {domain} can sign up on the Portal</span>
            <p className="text-xs text-gray-500 dark:text-gray-400">
              People with an {domain} address join as customers when they sign in at <span className="wrap-anywhere">{portalSignInUrl()}</span>. Someone with an invitation joins with the role in the invitation instead. When this is off, new people can only request access. Customers who already joined keep it.
            </p>
          </div>
        </label>
      </SettingsCard>
      <SettingsCard title="Default portal rights" icon={<ShieldCheck />} description="For every customer set to Default.">
        <PortalRightsRows humanNote="Setups where a person works on a step">
          <ChoiceToggle
            value={draft.domain_portal_human ? 'yes' : 'no'}
            onChange={v => onChange({ domain_portal_human: v === 'yes' })}
            options={[{ value: 'yes', label: 'Yes' }, { value: 'no', label: 'No' }]}
            size="sm"
            aria-label="Human translation"
            data-testid="customer-domain-human"
          />
        </PortalRightsRows>
      </SettingsCard>
    </>
  )
}

function joinedColumns(settings: OrgSettings): ColumnDef<MemberPageItem>[] {
  return [
  {
    id: 'customer',
    header: 'Customer',
    cell: ({ row: { original: m } }) => <NameCell name={m.name} sub={m.email} />,
  },
  {
    id: 'rights',
    header: 'Portal rights',
    size: 120,
    cell: ({ row: { original: m } }) => (
      <PortalRightsIcon human={effectivePortalHuman(m, settings)} testId={`domain-customer-rights-${m.id}`} />
    ),
  },
  {
    id: 'joined',
    header: 'Joined',
    size: 110,
    cell: ({ row: { original: m } }) => <span className="text-xs text-gray-400">{formatDate(m.created_at)}</span>,
  },
  ]
}

/** The customers who joined through the domain, page by page. */
function JoinedCard({ settings, domain }: { settings: OrgSettings; domain: string }) {
  const { go } = usePeopleNav()
  const columns = useMemo(() => joinedColumns(settings), [settings])
  const paged = usePagedQuery({
    pageKey: DOMAIN_JOINED_PAGE_KEY,
    queryKey: page => queryKeys.members.page(DOMAIN_JOINED_FILTERS, page),
    queryFn: (offset, limit) => listMembersPage(DOMAIN_JOINED_FILTERS, offset, limit),
  })
  return (
    <SettingsCard
      title={`Joined through @${domain}`}
      icon={<Users />}
      id="joined"
      flush
      summary={paged.total != null ? count(paged.total, 'customer') : undefined}
    >
      <PagedTable
        paged={paged}
        what="customers"
        emptyMessage={`Nobody has joined through @${domain} yet.`}
        columns={columns}
        onRowClick={m => go(orgCustomerPath(m.id))}
        rowTestId={m => `domain-customer-row-${m.id}`}
        rowClassName="cursor-pointer"
        testId="domain-customers-pages"
      />
    </SettingsCard>
  )
}

/**
 * The domain's window: its settings held as a draft until the footer Save,
 * which sends what changed in one request and goes back to the Customers list.
 */
function DomainEditor({ settings, domain }: { settings: OrgSettings; domain: string }) {
  const { go } = usePeopleNav()
  const queryClient = useQueryClient()
  const [draft, setDraft] = useState<DomainDraft>({
    open_registration: settings.open_registration,
    domain_portal_human: settings.domain_portal_human,
  })
  const change: Partial<DomainDraft> = {
    ...(draft.open_registration !== settings.open_registration && { open_registration: draft.open_registration }),
    ...(draft.domain_portal_human !== settings.domain_portal_human && { domain_portal_human: draft.domain_portal_human }),
  }
  const changed = Object.keys(change).length > 0
  const save = useMutationWithToast({
    mutationFn: (c: Partial<DomainDraft>) => updateOrgSettings(c),
    successMessage: savedMessage,
    errorMessage: 'Failed to save the email domain settings',
    // The customers who follow the domain change rights with it.
    invalidateKeys: [queryKeys.orgSettings.general, queryKeys.members.all],
    onSuccess: saved => {
      queryClient.setQueryData(queryKeys.orgSettings.general, saved)
      go(ORG_CUSTOMERS_PATH)
    },
  })
  return (
    <PersonDialog
      title={`Everyone at @${domain}`}
      saving={save.isPending}
      actions={
        <Button
          onClick={() => save.mutate(change)}
          disabled={!changed}
          disabledReason={NOTHING_CHANGED_REASON}
          loading={save.isPending}
          data-testid="customer-domain-save"
        >
          Save
        </Button>
      }
    >
      <div className="space-y-5">
        <DomainSettingsCards settings={settings} domain={domain} draft={draft} onChange={c => setDraft(d => ({ ...d, ...c }))} />
        <JoinedCard settings={settings} domain={domain} />
      </div>
    </PersonDialog>
  )
}

/**
 * People > Customers > the org's email domain (owner/admin): whether everyone
 * on it may use the portal, which workflows they may use, and who joined
 * through it. An org without a domain says so: its customers join by
 * invitation.
 */
export default function CustomerDomainPage() {
  const settingsQuery = useQuery({ queryKey: queryKeys.orgSettings.general, queryFn: getOrgSettings })
  const settings = settingsQuery.data
  if (settings?.domain) return <DomainEditor settings={settings} domain={settings.domain} />
  return (
    <PersonDialog title="Email domain">
      <QueryBoundary query={settingsQuery} what="email domain settings">{() => (
        <EmptyState
          message="Your organization has no email domain, so nobody joins through it. Customers join by invitation."
        />
      )}</QueryBoundary>
    </PersonDialog>
  )
}
