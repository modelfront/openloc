import { useState } from 'react'
import { Ellipsis, Puzzle, Sparkles, type LucideIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { isExtensionProvider, TRIAL_CREDIT_PROVIDER } from './vendor-catalog'
import { CopilotMark } from './CopilotMark'
import { McpIcon } from './McpIcon'

// Small square badge for a provider. An integration's logo is the icon in its
// zip, which the Store ships: the app draws no vendor logo of its own, so the
// app and the Store always show the same one. Only the badges that stand for
// no integration are drawn here: AI tools that connect over MCP, "any other
// tool", the trial AI credit, and the mock test engine.

// A mark drawn in its own colours, which a one-colour path cannot hold: it
// sits on a light badge, as on its app icon.
const COLOUR_MARK: Record<string, (props: { className?: string }) => React.ReactNode> = {
  copilot: CopilotMark,
}

// Badges that stand for a group, not one brand: `more` is "any other AI tool"
// on MCP settings, three dots on a neutral grey; `mcp` is any MCP client,
// black on light and white on dark; the trial AI credit has no vendor of its own.
const GLYPH: Record<string, { Icon: LucideIcon | ((props: { className?: string }) => React.ReactNode); className: string }> = {
  more: { Icon: Ellipsis, className: 'bg-gray-500 text-white dark:bg-gray-600' },
  mcp: { Icon: McpIcon, className: 'bg-black text-white dark:bg-white dark:text-black' },
  [TRIAL_CREDIT_PROVIDER]: { Icon: Sparkles, className: 'bg-gray-500 text-white dark:bg-gray-600' },
}

// Grey says "not a real vendor"; K keeps it apart from a real provider's M.
const MOCK = { mark: 'K', className: 'bg-gray-500 text-white' }

const BADGE = 'inline-flex size-5 shrink-0 items-center justify-center rounded text-[11px] font-semibold leading-none'

/**
 * Where the server serves an integration's icon: the Store's, for one the
 * Store signed, else the one in its zip. `fromZip` asks for the zip's copy,
 * for when the Store's image does not load. `version` (the integration's
 * `updated_at`) changes the address when its logo changes, so the browser
 * loads the new one.
 */
export const integrationIconURL = (id: string, fromZip = false, version?: string) => {
  const query = new URLSearchParams()
  if (fromZip) query.set('from', 'zip')
  if (version) query.set('v', version)
  const qs = query.toString()
  return `/api/ai/extensions/${encodeURIComponent(id)}/icon${qs ? `?${qs}` : ''}`
}

/** `version` is an added extension's `updated_at` (integrationIconURL). */
export function ProviderIcon({ provider, className, version }: { provider: string; className?: string; version?: string }) {
  const ColourMark = COLOUR_MARK[provider]
  if (ColourMark) {
    return (
      <span aria-hidden="true" className={cn(BADGE, 'bg-white ring-1 ring-inset ring-gray-200 dark:ring-gray-700', className)}>
        <ColourMark className="size-[70%]" />
      </span>
    )
  }

  const glyph = GLYPH[provider]
  if (glyph) {
    return (
      <span aria-hidden="true" className={cn(BADGE, glyph.className, className)}>
        <glyph.Icon className="size-[60%]" />
      </span>
    )
  }

  if (provider === 'mock') {
    return <span aria-hidden="true" className={cn(BADGE, MOCK.className, className)}>{MOCK.mark}</span>
  }

  const ext = isExtensionProvider(provider)
  const id = ext ? provider.slice('ext:'.length) : provider
  const src = integrationIconURL(id, false, version)
  return <IntegrationIcon key={src} src={src} retrySrc={integrationIconURL(id, true, version)} testId={`integration-icon-${id}`}
    fallback={ext ? <Puzzle className="size-[60%]" /> : (id[0] ?? '?').toUpperCase()} className={cn(BADGE, className)} />
}

/**
 * An integration's icon from `src`, else from `retrySrc` when `src` fails
 * (the Store cannot be reached), with `fallback` (on grey, or on
 * `fallbackClassName`) while it loads and when there is none.
 */
export function IntegrationIcon({ src, retrySrc, fallback, fallbackClassName = 'bg-gray-400 text-white dark:bg-gray-600', className, testId }: {
  src: string | undefined
  retrySrc?: string
  fallback: React.ReactNode
  fallbackClassName?: string
  className?: string
  testId?: string
}) {
  const [loaded, setLoaded] = useState(false)
  const [current, setCurrent] = useState(src)
  return (
    <span
      aria-hidden="true"
      className={cn(className, !loaded && fallbackClassName)}
      data-testid={testId}
      data-loaded={loaded || undefined}
    >
      {!loaded && fallback}
      {current && (
        <img
          src={current}
          alt=""
          // The icon address may send the browser to the Store's host: it learns nothing of the page.
          referrerPolicy="no-referrer"
          className={loaded ? 'size-full rounded-[inherit] object-contain' : 'hidden'}
          onLoad={() => setLoaded(true)}
          onError={() => {
            setLoaded(false)
            if (current !== retrySrc) setCurrent(retrySrc)
          }}
        />
      )}
    </span>
  )
}
