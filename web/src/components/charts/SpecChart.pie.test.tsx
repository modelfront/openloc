// A pie's slices as drawn. recharts draws nothing at jsdom's 0×0, so the
// container here hands the chart a fixed size and the sectors render as SVG.
import { cloneElement, type ComponentProps, type ReactElement } from 'react'
import { describe, it, expect, vi } from 'vitest'
import { render, waitFor } from '@testing-library/react'
import type { ChartSpec } from '@/api'
import { SpecChart } from './SpecChart'

vi.mock('recharts', async importOriginal => {
  const actual = await importOriginal<typeof import('recharts')>()
  return {
    ...actual,
    ResponsiveContainer: ({ children }: { children: ReactElement<{ width?: number; height?: number }> }) =>
      cloneElement(children, { width: 400, height: 220 }),
    // The end state, not a frame of the opening animation.
    Pie: (props: ComponentProps<typeof actual.Pie>) => <actual.Pie {...props} isAnimationActive={false} />,
  }
})

// One sector's angle, in degrees, from the chord of its outer arc: the path
// opens "M x0,y0 A r,r,0,large,sweep,x1,y1", and a slice this small is never
// past half a turn.
function sweep(path: Element): number {
  const nums = (path.getAttribute('d') ?? '').match(/-?\d+(\.\d+)?(e-?\d+)?/g)!.map(Number)
  const [x0, y0, r, , , , , x1, y1] = nums
  return (2 * Math.asin(Math.min(1, Math.hypot(x1 - x0, y1 - y0) / (2 * r))) * 180) / Math.PI
}

// The shape of a translation-origin pie: one source makes nearly all of it.
const skewed: ChartSpec = {
  type: 'pie', x_key: 'origin', series: ['segments'], units: { segments: 'segments' },
  data: [
    { origin: 'mt', segments: 9_900 },
    { origin: 'human', segments: 40 },
    { origin: 'tm', segments: 30 },
    { origin: 'propagation', segments: 20 },
    { origin: 'ape', segments: 10 },
  ],
}

describe('SpecChart pie', () => {
  it('draws every tiny slice wide enough to show its own colour, with no white border over it', async () => {
    const { container } = render(<SpecChart spec={skewed} />)
    await waitFor(() => expect(container.querySelectorAll('path.recharts-sector')).toHaveLength(5))
    const sectors = [...container.querySelectorAll('path.recharts-sector')]
    expect(new Set(sectors.map(s => s.getAttribute('fill'))).size).toBe(5)
    for (const s of sectors) {
      expect(s.getAttribute('stroke')).toBe('none')
      expect(sweep(s)).toBeGreaterThanOrEqual(3.9)
    }
  })
})
