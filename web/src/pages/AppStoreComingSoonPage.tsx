import { Store } from 'lucide-react'
import { PageContainer } from '@/components/layout/PageContainer'
import { Breadcrumbs } from '@/components/layout/Breadcrumbs'
import { SettingsCard } from '@/components/layout/SettingsCard'
import { TextLink } from '@/components/ui/text-link'

export const APP_STORE_COMING_SOON_PATH = '/integrations-store/coming-soon'

/**
 * Where Connect to the Store leads while the store does not answer yet. The
 * server checks the store on every Connect, so the button opens the store
 * itself as soon as it runs.
 */
export default function AppStoreComingSoonPage() {
  return (
    <PageContainer>
      <Breadcrumbs items={[{ label: 'OpenLoc Integration Store', to: '/integrations-store' }, { label: 'Coming soon' }]} />
      <SettingsCard
        title="The Store is coming soon"
        icon={<Store />}
        description="The OpenLoc Integration Store is not open yet. When it opens, you connect this server here and install connectors and AI providers from it."
        data-testid="app-store-coming-soon"
      >
        <p className="text-sm text-muted-foreground">
          Until then, an owner or admin can upload an integration as a zip file on{' '}
          <TextLink to="/integrations">Integrations</TextLink>.
        </p>
      </SettingsCard>
    </PageContainer>
  )
}
