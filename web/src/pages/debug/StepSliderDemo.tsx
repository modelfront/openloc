// Gallery demo for StepSlider (DebugPage): a few named stops, a caption that
// follows the value, and the disabled look.

import { useState } from 'react'
import { StepSlider } from '@/components/ui/step-slider'

const STOPS = [{ label: 'Low' }, { label: 'Medium' }, { label: 'High' }, { label: 'Max' }]
const CAPTIONS = ['Cheapest', 'Balanced', 'More, costs more', 'Most']

export function StepSliderDemo() {
  const [value, setValue] = useState(1)
  return (
    <div className="space-y-6">
      <StepSlider stops={STOPS} value={value} onChange={setValue} caption={CAPTIONS[value]} aria-label="Demo level" />
      <StepSlider stops={STOPS} value={2} onChange={() => {}} disabled aria-label="Demo level, disabled" />
    </div>
  )
}
