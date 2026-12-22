import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { FilterProfile } from '@/api'
import { FilterFormatGroupRow } from './FilterFormatGroupRow'

afterEach(cleanup)

const DEFAULT = { id: 1, name: 'Default', format: 'xml', builtin: true, org_default: false } as FilterProfile
const OWN = { id: 2, name: 'Catalog', format: 'xlsx', builtin: false, org_default: true } as FilterProfile

describe('FilterFormatGroupRow', () => {
  it('names the format, its files, its org default and how many configurations it holds', () => {
    const { container } = render(<FilterFormatGroupRow format="xlsx" count={3} orgDefault={OWN} open={false} onToggle={() => {}} />)
    expect(container).toHaveTextContent('Excel.xlsx · Org default: Catalog3 configurations')
  })

  it("adds the org's extra file endings to the format's own", () => {
    const { container } = render(<FilterFormatGroupRow format="txt" count={2} orgDefault={undefined} extraEndings={['.properties', '.props']} open={false} onToggle={() => {}} />)
    expect(container).toHaveTextContent('Plain text.txt, .properties, .props2 configurations')
  })

  it('marks a built-in default as built-in, counts one configuration in the singular, and explains XML', () => {
    const { container } = render(<FilterFormatGroupRow format="xml" count={1} orgDefault={DEFAULT} open={false} onToggle={() => {}} />)
    expect(container).toHaveTextContent('XML.xml · Org default: Default (built-in)1 configuration')
    expect(container).not.toHaveTextContent('configurations')
    expect(screen.getByLabelText('About XML files')).toBeInTheDocument()
  })

  it('opens and closes from the format name, which says which state it is in', () => {
    const onToggle = vi.fn()
    const { rerender } = render(<FilterFormatGroupRow format="xlsx" count={1} orgDefault={undefined} open={false} onToggle={onToggle} />)
    const toggle = screen.getByTestId('filter-profile-group-xlsx')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(toggle)
    expect(onToggle).toHaveBeenCalledTimes(1)
    rerender(<FilterFormatGroupRow format="xlsx" count={1} orgDefault={undefined} open onToggle={onToggle} />)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
  })
})
