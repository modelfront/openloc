import { beforeEach, describe, it, expect, vi } from 'vitest'
import { cleanup, render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  listTaskSteps: () => Promise.resolve(['Review', 'Translation']),
}))

import { TaskFilterBar } from './TaskFilterBar'
import { Where } from '../../test/router'

function renderBar(url = '/tasks') {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[url]}>
        <TaskFilterBar />
        <Where />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('TaskFilterBar', () => {
  beforeEach(() => localStorage.clear())

  it('picking a step writes ?step=', async () => {
    renderBar()
    fireEvent.click(screen.getByTestId('filter-step'))
    fireEvent.click(await screen.findByText('Review'))
    expect(screen.getByTestId('where')).toHaveTextContent('?step=Review')
    expect(screen.getByTestId('filter-step')).toHaveTextContent('Step:Review')
  })

  it('picking a deadline bucket writes ?deadline=, and All removes it', async () => {
    renderBar('/tasks?step=Review')
    fireEvent.click(screen.getByTestId('filter-deadline'))
    fireEvent.click(await screen.findByText('Due within 24h'))
    expect(screen.getByTestId('where')).toHaveTextContent('?step=Review&deadline=24h')

    fireEvent.click(screen.getByTestId('filter-deadline'))
    fireEvent.click(await screen.findByText('All'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\?step=Review$/)
  })

  it('shows no Clear button without filters', () => {
    renderBar()
    expect(screen.queryByTestId('filter-clear-all')).not.toBeInTheDocument()
  })

  it('Clear filters removes every filter, the search included', async () => {
    renderBar('/tasks?q=manual&step=Review&deadline=overdue')
    expect(screen.getByTestId('filter-clear-all')).toHaveTextContent('Clear filters (3)')

    fireEvent.click(screen.getByTestId('filter-clear-all'))
    // Past the search debounce, so a stale search can't come back.
    await new Promise(r => setTimeout(r, 400))

    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
    expect(screen.getByTestId('task-search')).toHaveValue('')
    await waitFor(() => expect(screen.queryByTestId('filter-clear-all')).not.toBeInTheDocument())
  })

  it('the Sort chip shows the default order and writes no param for it', () => {
    renderBar()
    expect(screen.getByTestId('task-sort')).toHaveTextContent('Sort:Deadline, soonest first')
    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
  })

  it('picking a key writes ?sort= in its natural direction', async () => {
    renderBar('/tasks?step=Review')
    fireEvent.click(screen.getByTestId('task-sort'))
    fireEvent.click(await screen.findByText('Word count'))
    expect(screen.getByTestId('where')).toHaveTextContent('?step=Review&sort=-words')
    expect(screen.getByTestId('task-sort')).toHaveTextContent('Sort:Word count, largest first')
  })

  it('the reverse button flips the order in one click and says which way it goes', () => {
    renderBar('/tasks?step=Review&sort=-words')
    const reverse = screen.getByTestId('task-sort-reverse')
    expect(reverse).toHaveAccessibleName('Reverse order: Word count, smallest first')

    fireEvent.click(reverse)
    expect(screen.getByTestId('where')).toHaveTextContent(/^\?step=Review&sort=words$/)
    expect(screen.getByTestId('task-sort')).toHaveTextContent('Sort:Word count, smallest first')
    expect(reverse).toHaveAccessibleName('Reverse order: Word count, largest first')
  })

  it('reversing the default order writes it, and reversing back removes the param', () => {
    renderBar('/tasks')
    fireEvent.click(screen.getByTestId('task-sort-reverse'))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\?sort=-deadline$/)
    expect(screen.getByTestId('task-sort')).toHaveTextContent('Sort:Deadline, latest first')
    fireEvent.click(screen.getByTestId('task-sort-reverse'))
    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
  })

  it('picking the default key again removes the param', async () => {
    renderBar('/tasks?sort=project')
    fireEvent.click(screen.getByTestId('task-sort'))
    fireEvent.click(await screen.findByText('Deadline'))
    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
  })

  it('Clear filters keeps the order', async () => {
    renderBar('/tasks?step=Review&sort=project')
    expect(screen.getByTestId('filter-clear-all')).toHaveTextContent('Clear filters (1)')
    fireEvent.click(screen.getByTestId('filter-clear-all'))
    await new Promise(r => setTimeout(r, 400))
    expect(screen.getByTestId('where')).toHaveTextContent(/^\?sort=project$/)
  })

  it('remembers the chosen order for the next visit, and a link still wins', async () => {
    renderBar()
    fireEvent.click(screen.getByTestId('task-sort'))
    fireEvent.click(await screen.findByText('Project'))
    fireEvent.click(screen.getByTestId('task-sort-reverse'))
    cleanup()

    renderBar('/tasks')
    expect(screen.getByTestId('task-sort')).toHaveTextContent('Sort:Project, Z to A')
    cleanup()

    renderBar('/tasks?sort=-words')
    expect(screen.getByTestId('task-sort')).toHaveTextContent('Sort:Word count, largest first')
  })

  it('going back to the default order works when the order came from the browser', async () => {
    localStorage.setItem('tasks.sort', '-words')
    renderBar('/tasks')
    expect(screen.getByTestId('task-sort')).toHaveTextContent('Sort:Word count, largest first')
    // The remembered order is copied into the URL, which then says what is shown.
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\?sort=-words$/))

    fireEvent.click(screen.getByTestId('task-sort'))
    fireEvent.click(await screen.findByText('Deadline'))
    expect(screen.getByTestId('task-sort')).toHaveTextContent('Sort:Deadline, soonest first')
    expect(screen.getByTestId('where')).toBeEmptyDOMElement()
    expect(localStorage.getItem('tasks.sort')).toBe('')
  })
})
