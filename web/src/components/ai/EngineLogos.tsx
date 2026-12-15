import type { RouterEngine } from '@/api'
import { Hint } from '@/components/ui/tooltip'
import { ProviderIcon } from '@/components/ai/ProviderIcon'

/**
 * The logos of the engines a router (or a portal setup) may use, one per
 * provider, each named by its engine on hover and to screen readers. Nothing
 * when there are none.
 */
export function EngineLogos({ engines, testId }: { engines: RouterEngine[] | undefined; testId?: string }) {
  if (!engines?.length) return null
  return (
    <span className="inline-flex items-center gap-1" data-testid={testId}>
      {engines.map(e => (
        <Hint key={e.provider} label={e.name}>
          <span role="img" aria-label={e.name}><ProviderIcon provider={e.provider} className="size-4 text-[9px]" /></span>
        </Hint>
      ))}
    </span>
  )
}
