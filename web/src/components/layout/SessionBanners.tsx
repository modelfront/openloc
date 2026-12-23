import { DemoBanner } from '@/components/demo/DemoBanner'
import { GetStartedStrip } from '@/components/get-started/GetStartedStrip'
import { AssistantKeyBanner } from './AssistantKeyBanner'
import { ImpersonationBanner } from './ImpersonationBanner'
import { ServerAddressBanner } from './ServerAddressBanner'
import { SharedAccessBanner } from './SharedAccessBanner'
import { StoreAccessBanner } from './StoreAccessBanner'
import { StoreTermsBanner } from './StoreTermsBanner'
import { TestOrgBanner } from './TestOrgBanner'

/**
 * Every banner of the app, top to bottom, for AppFrame's `banners`. Each one
 * renders nothing while it has nothing to say.
 */
export function AppBanners({ impersonating, demo, isInstanceAdmin, assistant }: {
  impersonating: boolean
  demo: boolean
  isInstanceAdmin: boolean
  assistant: boolean
}) {
  return (
    <>
      {/* A platform operator is viewing this org via "Open": kept prominent so
          they don't mistake it for their own org. Exit returns to the org picker. */}
      {impersonating && <ImpersonationBanner />}
      {demo && <DemoBanner />}
      {/* The status route answers instance admins only. */}
      {isInstanceAdmin && !impersonating && !demo && <StoreAccessBanner />}
      {/* Owners and admins: the browser is not at the server's own address. */}
      {!demo && <ServerAddressBanner />}
      {/* Owners and admins: the Store changed a paper the org accepted. */}
      {!demo && !impersonating && <StoreTermsBanner />}
      {/* A server we host and share: the org's trial and its end. */}
      {!demo && <SharedAccessBanner />}
      {/* The assistant has no key to answer with. */}
      {!demo && assistant && <AssistantKeyBanner />}
      {/* A test organization: the mark on every page, under the trial it shares. */}
      <TestOrgBanner />
      {/* Start, while it is not done: on every page but its own. */}
      <GetStartedStrip />
    </>
  )
}

/** A customer sees only two banners: an operator viewing their org, and the test-organization mark. */
export function PortalBanners({ impersonating }: { impersonating: boolean }) {
  return (
    <>
      {impersonating && <ImpersonationBanner />}
      <TestOrgBanner />
    </>
  )
}
