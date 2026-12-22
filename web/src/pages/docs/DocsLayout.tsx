import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { PageContainer } from '@/components/layout/PageContainer'
import { ThemeToggle } from '@/components/layout/ThemeToggle'
import { HeaderDecorations, HeaderIcons } from '@/components/layout/HeaderDecorations'
import { Wordmark } from '@/components/layout/Wordmark'
import { PaletteProvider } from '@/components/PaletteProvider'
import { TextLink } from '@/components/ui/text-link'
import { TestOrgBanner } from '@/components/layout/TestOrgBanner'
import { SOURCE_URL } from '@/lib/source-code'
import { useAppConfig } from './DocsHost'

/**
 * The page frame of the docs and the API docs: a slim header over the content,
 * without the app's nav rail. Signed in on the app's address, it leads back
 * into the app; signed out, and always on the docs host, "Open app" opens the
 * app on its own address. Signed in, a test organization's mark is on top.
 * `banner` is the docs set's own strip across the top of the window (the API
 * docs' StoreDeveloperBanner), under the test organization's mark.
 */
export function DocsLayout({ signedIn, banner, children }: { signedIn: boolean; banner?: ReactNode; children: ReactNode }) {
  return (
    <div className="h-screen flex flex-col bg-background overflow-clip">
      {/* Signed out there is no saved appearance to fetch; the palette still
          follows the theme button. */}
      <PaletteProvider anonymous={!signedIn} />
      {signedIn && <TestOrgBanner />}
      {banner}
      <header className="relative isolate h-12 shrink-0 border-b border-gray-200 dark:border-gray-800 bg-card">
        <HeaderDecorations />
        <PageContainer width="docsBar" className="flex h-full items-center justify-between">
          <div className="flex items-baseline gap-2">
            <a href="https://openloc.com" target="_blank" rel="noopener noreferrer" className="hover:underline"><Wordmark /></a>
            <ReleaseVersion />
          </div>
          <HeaderIcons />
          <div className="flex items-center gap-2">
            <ThemeToggle anonymous={!signedIn} />
            {signedIn ? <BackToApp /> : <OpenApp />}
          </div>
        </PageContainer>
      </header>
      <main className="flex-1 overflow-y-auto [--scroll-inset-top:--spacing(6)] pt-(--scroll-inset-top)">{children}</main>
    </div>
  )
}

// The public release this build is, linked to the source code, on the public
// docs sites only. The app's own docs and a build that is not a release (a
// development or self-built one) show nothing.
function ReleaseVersion() {
  const { data: config } = useAppConfig()
  if (!config?.release_version || !(config.docs_host || config.developer_host)) return null
  return (
    <TextLink tone="muted" href={SOURCE_URL} newTab newTabIcon={false} className="text-xs">
      {config.release_version}
    </TextLink>
  )
}

function BackToApp() {
  return (
    <Button variant="outline" size="sm" nativeButton={false} render={<Link to="/" />}>
      Back to app
    </Button>
  )
}

// The app's home on its own address: someone signed in to the app lands in
// it, someone signed out is asked to sign in. The docs host cannot tell which
// (the session cookie belongs to the app's address), hence one button for both.
function OpenApp() {
  const { data: config } = useAppConfig()
  const href = config?.app_url ? `${config.app_url.replace(/\/+$/, '')}/` : '/'
  return (
    <Button variant="outline" size="sm" nativeButton={false} render={<a href={href} target="_blank" rel="noopener noreferrer" />}>
      Open app
    </Button>
  )
}
