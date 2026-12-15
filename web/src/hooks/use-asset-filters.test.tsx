import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, useLocation } from 'react-router-dom'
import { useAssetFilters } from './use-asset-filters'

function Probe() {
  const { filters, set, clear } = useAssetFilters()
  const { search } = useLocation()
  return (
    <>
      <span data-testid="filters">{JSON.stringify(filters)}</span>
      <span data-testid="search">{search}</span>
      <button type="button" onClick={() => set.createdBy(7)}>creator</button>
      <button type="button" onClick={() => set.customerId(3)}>customer</button>
      <button type="button" onClick={() => set.source('en')}>source</button>
      <button type="button" onClick={() => set.target(null)}>no target</button>
      <button type="button" onClick={() => set.regex(true)}>regex</button>
      <button type="button" onClick={clear}>clear</button>
    </>
  )
}

function renderProbe(initialUrl: string) {
  render(
    <MemoryRouter initialEntries={[initialUrl]}>
      <Probe />
    </MemoryRouter>,
  )
}

const filters = () => JSON.parse(screen.getByTestId('filters').textContent ?? '{}')
const search = () => screen.getByTestId('search').textContent ?? ''

describe('useAssetFilters', () => {
  it('reads every filter from the URL', () => {
    renderProbe('/memories?q=legal&regex=1&created_by=42&customer_id=5&source=en&target=de')
    expect(filters()).toEqual({ q: 'legal', regex: true, createdBy: 42, customerId: 5, source: 'en', target: 'de' })
  })

  it('reads an empty URL as no filter', () => {
    renderProbe('/memories')
    expect(filters()).toEqual({ q: '', regex: false, createdBy: null, customerId: null, source: null, target: null })
  })

  it.each(['', 'abc', '0', '-3', '1.5'])('ignores the non-id value %o', (raw) => {
    renderProbe(`/memories?created_by=${raw}&customer_id=${raw}`)
    expect(filters()).toMatchObject({ createdBy: null, customerId: null })
  })

  it('reads only regex=1 as the Regex option', () => {
    renderProbe('/memories?regex=true')
    expect(filters().regex).toBe(false)
  })

  it('writes each filter without dropping unrelated params', async () => {
    renderProbe('/memories?q=glossary&target=fr&tab=x')
    await userEvent.click(screen.getByText('creator'))
    await userEvent.click(screen.getByText('customer'))
    await userEvent.click(screen.getByText('source'))
    await userEvent.click(screen.getByText('regex'))
    expect(filters()).toMatchObject({ createdBy: 7, customerId: 3, source: 'en', target: 'fr', regex: true })
    expect(search()).toContain('q=glossary')

    await userEvent.click(screen.getByText('no target'))
    expect(filters().target).toBeNull()
    expect(search()).not.toContain('target=')
  })

  it('clears its own params and keeps the others', async () => {
    renderProbe('/memories?q=legal&regex=1&created_by=42&customer_id=5&source=en&target=de&tab=x')
    await userEvent.click(screen.getByText('clear'))
    expect(search()).toBe('?tab=x')
  })
})
