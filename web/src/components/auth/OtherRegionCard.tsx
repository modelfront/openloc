import { Building2 } from 'lucide-react'
import type { HostingInstance } from '@/api'
import { Button } from '@/components/ui/button'
import { regionCode } from '@/lib/regions'
import { AuthCard } from './AuthCard'
import { ContactTeam } from './ContactTeam'

/** The card's heading, also the page's title. */
export const OTHER_REGION_TITLE = 'Looking for your team?'

/**
 * For a person who came to the wrong region: their email domain's
 * organization is on another server we host, where they sign in.
 */
export function OtherRegionCard({ instance }: { instance: HostingInstance }) {
  const region = regionCode(instance.region)
  return (
    <AuthCard
      icon={<Building2 />}
      title={OTHER_REGION_TITLE}
      subtitle={<span data-testid="other-region">Your organization is on {region} hosting. Sign in or create an account there with your work email.</span>}
    >
      <Button className="w-full" nativeButton={false} role="link" render={<a href={instance.url} />} data-testid="switch-region">
        Switch to {region}
      </Button>
      <ContactTeam />
    </AuthCard>
  )
}
