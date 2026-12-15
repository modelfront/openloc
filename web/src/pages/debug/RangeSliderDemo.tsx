// Gallery demo for RangeSlider (DebugPage): a from–to TM match range with its
// value beside it (more room from 50 %), the range of one value, and the
// disabled look.

import { useState } from 'react'
import { RangeSlider } from '@/components/ui/range-slider'

// Every fifth percent below 50, every percent from 50 to 101.
const STOPS = [...Array.from({ length: 10 }, (_, i) => i * 5), ...Array.from({ length: 52 }, (_, i) => 50 + i)]

export function RangeSliderDemo() {
  const [range, setRange] = useState<[number, number]>([95, 101])
  const label = (r: readonly [number, number]) => (r[0] === r[1] ? `${r[0]} %` : `${r[0]}–${r[1]} %`)
  return (
    <div className="space-y-4">
      <div className="flex items-center gap-3">
        <RangeSlider stops={STOPS} value={range} onChange={setRange} getAriaLabel={t => (t === 0 ? 'Lowest match' : 'Highest match')} />
        <span className="text-sm tabular-nums">{label(range)}</span>
      </div>
      <div className="flex items-center gap-3">
        <RangeSlider stops={STOPS} value={[100, 100]} onChange={() => {}} getAriaLabel={t => `One value, thumb ${t + 1}`} />
        <span className="text-sm tabular-nums">100 %</span>
      </div>
      <RangeSlider stops={STOPS} value={[75, 94]} onChange={() => {}} disabled getAriaLabel={t => `Disabled, thumb ${t + 1}`} />
    </div>
  )
}
