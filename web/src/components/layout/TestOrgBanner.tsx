import { useQuery } from '@tanstack/react-query'
import { Factory, FlaskConical, Info } from 'lucide-react'
import { getMe } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { useTestOrg } from '@/hooks/useTestOrg'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { BannerIcon, SessionBanner, SessionBannerAction } from './SessionBanner'

// A test organization's limits, on every plan and server.
const LIMITS: [string, string][] = [
  ['Words a month', '100,000'],
  ['of them new human words', '10,000'],
  ['Storage', '1 GB'],
]

const limitsCard = (
  <div data-testid="test-org-limits">
    <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1">
      {LIMITS.map(([what, value]) => (
        <div key={what} className="contents">
          <dt className="text-muted-foreground">{what}</dt>
          <dd className="text-right font-medium">{value}</dd>
        </div>
      ))}
    </dl>
    <div className="mt-2 space-y-1 border-t pt-2 text-muted-foreground">
      <p>Past a limit, new work stops until the next month.</p>
      <p>Projects and files are deleted 60 days after their last change.</p>
    </div>
  </div>
)

/**
 * The mark of a test organization, shown on every page: the flask is test and
 * the factory is prod, here and in the account menu. One line, its limits
 * in a card that opens on hover, and on a tap, a click or Enter, since a phone
 * has no hover.
 */
export function TestOrgBanner() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const { back } = useTestOrg()
  if (me?.test_of == null) return null
  return (
    <SessionBanner
      icon={FlaskConical}
      action={<SessionBannerAction onClick={back}><BannerIcon icon={Factory} />Back to {me.tenant_name} prod</SessionBannerAction>}
    >
      You’re on <strong>{me.tenant_name} test</strong>. It’s completely separate from prod.{' '}
      <Popover>
        <PopoverTrigger
          openOnHover
          delay={100}
          className="cursor-pointer underline underline-offset-2 outline-offset-2"
        >
          <BannerIcon icon={Info} />Limits
        </PopoverTrigger>
        <PopoverContent size="compact" side="bottom">{limitsCard}</PopoverContent>
      </Popover>.{' '}
      {me.usage_counted && 'It does not count towards prod usage. '}
      For real work, use prod.
    </SessionBanner>
  )
}
