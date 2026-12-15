import { describe, it, expect, afterEach, vi } from 'vitest'
import { render, screen, cleanup, fireEvent } from '@testing-library/react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { Button } from '@/components/ui/button'
import { CatalogueList, CatalogueRow, ExtensionMark } from './CatalogueRow'

function Where() {
  const { pathname } = useLocation()
  return <output data-testid="location">{pathname}</output>
}

function setup() {
  const open = vi.spyOn(window, 'open').mockReturnValue(null)
  render(
    <MemoryRouter initialEntries={['/list']}>
      <Where />
      <Routes>
        <Route path="*" element={(
          <CatalogueList>
            <CatalogueRow id="acme" name="Acme" to="/items/acme" testId="row" action={<Button variant="outline" size="sm">Other</Button>} />
          </CatalogueList>
        )} />
      </Routes>
    </MemoryRouter>,
  )
  return open
}

afterEach(() => { cleanup(); vi.restoreAllMocks() })

describe('CatalogueRow with a page of its own', () => {
  it('opens the page in this tab on a plain click anywhere on the row', () => {
    const open = setup()
    fireEvent.click(screen.getByTestId('row'))
    expect(screen.getByTestId('location')).toHaveTextContent('/items/acme')
    expect(open).not.toHaveBeenCalled()
  })

  it.each([
    ['Cmd+click', { metaKey: true }],
    ['Ctrl+click', { ctrlKey: true }],
  ])('opens the page in a new tab on %s and stays where it is', (_, modifier) => {
    const open = setup()
    fireEvent.click(screen.getByTestId('row'), modifier)
    expect(open).toHaveBeenCalledWith('/items/acme', '_blank', 'noopener')
    expect(screen.getByTestId('location')).toHaveTextContent('/list')
  })

  it('opens the page in a new tab on a middle click, and not on a right click', () => {
    const open = setup()
    fireEvent(screen.getByTestId('row'), new MouseEvent('auxclick', { bubbles: true, button: 2 }))
    expect(open).not.toHaveBeenCalled()
    fireEvent(screen.getByTestId('row'), new MouseEvent('auxclick', { bubbles: true, button: 1 }))
    expect(open).toHaveBeenCalledWith('/items/acme', '_blank', 'noopener')
    expect(screen.getByTestId('location')).toHaveTextContent('/list')
  })

  it('leaves a click on a button inside the row to that button', () => {
    const open = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Other' }))
    expect(screen.getByTestId('location')).toHaveTextContent('/list')
    expect(open).not.toHaveBeenCalled()
  })
})

describe('ExtensionMark', () => {
  // A Store row that gets added stays mounted: its tile follows the new
  // address, even after the Store's image failed to load.
  it('loads the new icon when its address changes', () => {
    const { rerender } = render(<ExtensionMark id="fresh" name="Fresh QE" src="https://store.example.com/icons/fresh/1.0.0" />)
    const tile = () => screen.getByTestId('integration-icon-fresh')
    fireEvent.error(tile().querySelector('img')!)
    expect(tile().querySelector('img')).toBeNull()

    rerender(<ExtensionMark id="fresh" name="Fresh QE" src="/api/ai/extensions/fresh/icon" retrySrc="/api/ai/extensions/fresh/icon?from=zip" />)
    expect(tile().querySelector('img')).toHaveAttribute('src', '/api/ai/extensions/fresh/icon')
    fireEvent.load(tile().querySelector('img')!)
    expect(tile()).toHaveAttribute('data-loaded', 'true')
  })
})
