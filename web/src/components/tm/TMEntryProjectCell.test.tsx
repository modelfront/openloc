import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import type { TMEntry } from '@/api'
import { TMEntryProjectCell } from './TMEntryProjectCell'

const entry = (over: Partial<TMEntry>): TMEntry => ({
  id: 7, tm_id: 1, source_language: 'en', target_language: 'de',
  source_text: 'Hello', target_text: 'Hallo', created_at: '', status: 'confirmed', ...over,
})

const renderCell = (e: TMEntry) => render(<MemoryRouter><TMEntryProjectCell entry={e} /></MemoryRouter>)

describe('TMEntryProjectCell', () => {
  it('marks a pending entry and links the project that wrote it', () => {
    renderCell(entry({ status: 'pending', project_id: 12, project_name: 'Spring launch' }))
    expect(screen.getByTestId('tm-entry-pending')).toHaveTextContent('Pending')
    expect(screen.getByRole('link', { name: 'Spring launch' })).toHaveAttribute('href', '/projects/12')
  })

  it('links a confirmed entry to its project without the pending mark', () => {
    renderCell(entry({ project_id: 12, project_name: 'Spring launch' }))
    expect(screen.queryByTestId('tm-entry-pending')).toBeNull()
    expect(screen.getByRole('link', { name: 'Spring launch' })).toBeInTheDocument()
  })

  it('shows a dash for an imported entry', () => {
    renderCell(entry({}))
    expect(screen.queryByRole('link')).toBeNull()
    expect(screen.getByText('—')).toBeInTheDocument()
  })
})
