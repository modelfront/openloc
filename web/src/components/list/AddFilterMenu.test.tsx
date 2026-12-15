// AddFilterMenu — the filter icon of a bar that shows a chip only for the
// filters in use. A filter in use is marked `active`: the list leaves it out,
// but a menu open on it stays there, so a filter of several values takes them
// all in one visit. The icon goes once every filter is in use.

import { useState } from 'react'
import { describe, it, expect } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { AddFilterMenu } from './AddFilterMenu'
import { FilterOption } from './FilterChip'

const OPTIONS: Record<string, string[]> = { kind: ['Bug', 'Feature'], area: ['Editor', 'TM'] }

// A bar's state, as a page keeps it: each filter's picks.
function Bar() {
  const [values, setValues] = useState<Record<string, string[]>>({ kind: [], area: [] })
  const toggle = (key: string, v: string) =>
    setValues(all => ({ ...all, [key]: all[key].includes(v) ? all[key].filter(x => x !== v) : [...all[key], v] }))
  return (
    <>
      <AddFilterMenu testId="menu" filters={Object.keys(OPTIONS).map(key => ({
        key, label: key, searchable: false, active: values[key].length > 0,
        options: () => OPTIONS[key].map(v => (
          <FilterOption key={v} multi selected={values[key].includes(v)} onClick={() => toggle(key, v)} data-testid={`${key}-${v}`}>{v}</FilterOption>
        )),
      }))} />
      <output data-testid="values">{JSON.stringify(values)}</output>
    </>
  )
}

describe('AddFilterMenu', () => {
  it('stays on a filter after its first pick, so several values can be ticked', async () => {
    render(<Bar />)
    fireEvent.click(screen.getByTestId('menu'))
    fireEvent.click(await screen.findByTestId('menu-option-kind'))
    fireEvent.click(await screen.findByTestId('kind-Bug'))
    // Now in use, kind is still the open step.
    fireEvent.click(screen.getByTestId('kind-Feature'))
    expect(screen.getByTestId('values')).toHaveTextContent('{"kind":["Bug","Feature"],"area":[]}')
    expect(screen.getByTestId('kind-Bug')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('kind-Bug')).toHaveFocus()
  })

  it('lists only the filters not in use, and Back returns to that list', async () => {
    render(<Bar />)
    fireEvent.click(screen.getByTestId('menu'))
    fireEvent.click(await screen.findByTestId('menu-option-kind'))
    fireEvent.click(await screen.findByTestId('kind-Bug'))
    fireEvent.click(screen.getByTestId('menu-back'))
    expect(await screen.findByTestId('menu-option-area')).toBeInTheDocument()
    expect(screen.queryByTestId('menu-option-kind')).not.toBeInTheDocument()
  })

  it('goes from the bar once every filter is in use and its menu closes', async () => {
    render(<Bar />)
    fireEvent.click(screen.getByTestId('menu'))
    fireEvent.click(await screen.findByTestId('menu-option-kind'))
    fireEvent.click(await screen.findByTestId('kind-Bug'))
    fireEvent.click(screen.getByTestId('menu-back'))
    fireEvent.click(await screen.findByTestId('menu-option-area'))
    fireEvent.click(await screen.findByTestId('area-TM'))
    // Open on the last filter, the icon stays until the menu closes.
    expect(screen.getByTestId('menu')).toBeInTheDocument()
    fireEvent.keyDown(screen.getByTestId('area-TM'), { key: 'Escape' })
    await waitFor(() => expect(screen.queryByTestId('menu')).not.toBeInTheDocument())
  })
})
