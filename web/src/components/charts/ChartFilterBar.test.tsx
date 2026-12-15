// A chart's own filter row names the value it filters by, even when the window
// has no data for it.
import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { ChartFilterBar } from './ChartFilterBar'
import { LabelNamesProvider } from './label-names'

describe('ChartFilterBar', () => {
  it('shows the selected value even when it is not among the options', () => {
    render(
      <LabelNamesProvider names={{ 'label:12': 'Domain' }}>
        <ChartFilterBar
          controls={['label:12']}
          values={{ 'label:12': 'Legal' }}
          inherited={{}}
          options={{ 'label:12': [] }}
          onChange={vi.fn()}
        />
      </LabelNamesProvider>,
    )
    expect(screen.getByTestId('chart-filter-label-12')).toHaveTextContent('Legal')
  })
})
