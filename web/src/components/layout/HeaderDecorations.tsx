import type { ComponentType } from 'react'
import { useEventTheme } from '@/hooks/useAppearance'
import { EltiemesoIcons } from './header-decor/eltiemeso'
import { HalloweenEdges, HalloweenIcons } from './header-decor/halloween'
import { SnowEdges, SnowIcons } from './header-decor/snow'
import { IconZone } from './header-decor/zone'

// The header's decorations for each event theme, keyed by palette id
// (internal/appearance/palettes.go), in two parts. The icons go in the icon
// zone, a flex item between the org switcher and the controls
// (header-decor/zone.tsx); the edge pieces (cobwebs, a snow drift) go in a
// layer over the whole header. Both sit behind the header's controls: the
// header must be `relative isolate`, and nothing here takes a click or
// reaches a screen reader.

type EventDecor = { icons: ComponentType; edges?: ComponentType }

export const EVENT_HEADER_DECORATIONS: Record<string, EventDecor> = {
  eltiemeso: { icons: EltiemesoIcons },
  'new-year': { icons: SnowIcons, edges: SnowEdges },
  halloween: { icons: HalloweenIcons, edges: HalloweenEdges },
}

function useEventDecor(): EventDecor | undefined {
  return EVENT_HEADER_DECORATIONS[useEventTheme()?.id ?? '']
}

/** The edge layer over the whole header for the palette on screen; nothing
 *  outside event themes or for a theme without edge pieces. */
export function HeaderDecorations() {
  const Edges = useEventDecor()?.edges
  if (!Edges) return null
  return (
    <div aria-hidden="true" data-testid="header-decorations" className="pointer-events-none absolute inset-0 -z-10 overflow-hidden">
      <Edges />
    </div>
  )
}

/** The icon zone between the org switcher and the controls. Without an event
 *  theme it is an empty spacer, so the header's layout is the same either way. */
export function HeaderIcons() {
  const Icons = useEventDecor()?.icons
  return <IconZone>{Icons && <Icons />}</IconZone>
}
