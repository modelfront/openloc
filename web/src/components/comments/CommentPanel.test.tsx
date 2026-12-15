// Comment threads in the editor sidebar: replies go to the thread, Resolve
// and Reopen act on the thread's first comment, resolved threads wait behind
// a toggle, and only your own or AI comments offer Delete.
import type { ComponentProps } from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useNavigate, type NavigateFunction } from 'react-router-dom'
import userEvent from '@testing-library/user-event'
import type { SegmentComment } from '@/api'
import CommentPanel from '../CommentPanel'
import { typeIntoTiptap } from '@/test/tiptap'
import { renderAtRoute, Where } from '@/test/router'
import { expectNoTooltip, expectTooltip } from '@/test/tooltip'

const mockList = vi.fn()
const mockCreate = vi.fn()
const mockResolve = vi.fn()
const mockMentionable = vi.fn()

// One mock: '../api' and '@/api' are the same module.
vi.mock('@/api', () => ({
  listComments: (...a: unknown[]) => mockList(...a),
  createComment: (...a: unknown[]) => mockCreate(...a),
  deleteComment: vi.fn(),
  setCommentThreadResolved: (...a: unknown[]) => mockResolve(...a),
  getMe: () => Promise.resolve({ id: 7 }),
  listMentionable: (...a: unknown[]) => mockMentionable(...a),
}))

function comment(id: number, over: Partial<SegmentComment> = {}): SegmentComment {
  return {
    id, translation_id: 5, parent_id: null, user_id: 7, author_name: 'Me', author_email: null,
    content: `text ${id}`, created_at: '2026-11-16T10:00:00Z', deleted: false, resolved_at: null,
    resolved_by_name: null, mentions: [], anchor_side: null, anchor_start: null,
    anchor_end: null, anchor_quote: null, internal: false, ...over,
  }
}

function renderPanel(url = '/edit', props: Partial<ComponentProps<typeof CommentPanel>> = {}) {
  return renderAtRoute(<CommentPanel translationId={5} {...props} />, { url, path: '/edit' })
}

beforeEach(() => {
  vi.clearAllMocks()
  mockCreate.mockResolvedValue(comment(99))
  mockResolve.mockResolvedValue(undefined)
  mockMentionable.mockResolvedValue([{ kind: 'user', id: 42, name: 'Lena Ling' }, { kind: 'vendor', id: 3, name: 'Vendor One' }])
})

describe('CommentPanel threads', () => {
  it('posts a reply into the thread it answers', async () => {
    mockList.mockResolvedValue([comment(1, { user_id: 8, author_name: 'Ann' }), comment(2, { parent_id: 1 })])
    renderPanel()

    const thread = await screen.findByTestId('comment-thread')
    expect(within(thread).getByText('text 2')).toBeInTheDocument()
    await userEvent.click(within(thread).getByTestId('comment-reply'))
    typeIntoTiptap(await within(thread).findByTestId('comment-reply-input'), 'Agreed')
    await userEvent.click(within(thread).getByTestId('comment-reply-add'))

    await waitFor(() => expect(mockCreate).toHaveBeenCalledWith(5, 'Agreed', 1, undefined, undefined))
  })

  it('loads the people for an @ typed in a reply box too', async () => {
    mockList.mockResolvedValue([comment(1, { user_id: 8, author_name: 'Ann' })])
    renderPanel()

    const thread = await screen.findByTestId('comment-thread')
    await userEvent.click(within(thread).getByTestId('comment-reply'))
    expect(mockMentionable).not.toHaveBeenCalled()
    typeIntoTiptap(await within(thread).findByTestId('comment-reply-input'), 'Ask @le')
    await waitFor(() => expect(mockMentionable).toHaveBeenCalledWith(5))
    expect(await screen.findByTestId('mention-option')).toHaveTextContent('Lena Ling')
  })

  it('resolves an open thread and hides resolved ones behind a toggle', async () => {
    mockList.mockResolvedValue([
      comment(1),
      comment(2, { resolved_at: '2026-11-16T11:00:00Z', resolved_by_name: 'Ann', content: 'old remark' }),
    ])
    renderPanel()

    const open = await screen.findByTestId('comment-thread')
    expect(screen.queryByText('old remark')).not.toBeInTheDocument()
    await userEvent.click(within(open).getByTestId('comment-resolve'))
    await waitFor(() => expect(mockResolve).toHaveBeenCalledWith(5, 1, true))

    await userEvent.click(screen.getByTestId('comment-show-resolved'))
    const resolved = screen.getAllByTestId('comment-thread').find(t => t.dataset.resolved)!
    expect(within(resolved).getByText('old remark')).toBeInTheDocument()
    expect(within(resolved).getByTestId('comment-resolved-by')).toHaveTextContent('Resolved by Ann')
    await userEvent.click(within(resolved).getByTestId('comment-reopen'))
    await waitFor(() => expect(mockResolve).toHaveBeenCalledWith(5, 2, false))
  })

  it('offers Delete only on your own and AI comments, and shows a deleted first comment as a placeholder', async () => {
    mockList.mockResolvedValue([
      comment(1, { deleted: true, user_id: null, author_name: null, content: '' }),
      comment(2, { parent_id: 1, user_id: 8, author_name: 'Ann' }),
      comment(3, { user_id: null, author_name: null, content: 'AI remark' }),
      comment(4, { user_id: 7 }),
    ])
    renderPanel()

    await screen.findAllByTestId('comment-thread')
    expect(screen.getByTestId('comment-deleted')).toHaveTextContent('Comment deleted')
    const deletable = screen.getAllByTestId('comment-delete').map(b => b.closest('[data-comment-id]')!.getAttribute('data-comment-id'))
    expect(deletable).toEqual(['3', '4'])
  })

  it('mentions a person picked after @, and shows mentions by name, yours in blue', async () => {
    mockList.mockResolvedValue([
      comment(1, { content: 'Ask @[user:7] and @[vendor:3]', mentions: [
        { kind: 'user', id: 7, name: 'Me' }, { kind: 'vendor', id: 3, name: 'Vendor One' },
      ] }),
    ])
    renderPanel()

    const chips = await screen.findAllByTestId('comment-mention')
    expect(chips.map(c => c.textContent)).toEqual(['@Me', '@Vendor One'])
    expect(chips[0].className).not.toEqual(chips[1].className)

    const input = screen.getByTestId('comment-input')
    // The people load only once someone types @.
    expect(mockMentionable).not.toHaveBeenCalled()
    typeIntoTiptap(input, 'Please check @le')
    await waitFor(() => expect(mockMentionable).toHaveBeenCalledWith(5))
    const option = await screen.findByTestId('mention-option')
    expect(option).toHaveTextContent('Lena Ling')
    fireEvent.mouseDown(option)
    expect(input.querySelector('[data-mention="user:42"]')).toHaveTextContent('@Lena Ling')

    await userEvent.click(screen.getByTestId('comment-add'))
    await waitFor(() => expect(mockCreate).toHaveBeenCalledWith(5, 'Please check @[user:42]', undefined, undefined, undefined))
  })

  it('rings the thread a notice links to, opening the resolved list for it, and drops the link from the URL', async () => {
    mockList.mockResolvedValue([comment(1), comment(2, { resolved_at: '2026-11-16T11:00:00Z' })])
    renderPanel('/edit?seg=9&comment=2')

    await waitFor(() => expect(document.querySelector('[data-thread-id="2"]')).toHaveAttribute('data-attention'))
    expect(document.querySelector('[data-thread-id="1"]')).not.toHaveAttribute('data-attention')
    // Exactly "?seg=9": the starting "?seg=9&comment=2" contains it too.
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\?seg=9$/))
    // The resolved thread stays open after the link is gone.
    expect(document.querySelector('[data-thread-id="2"]')).toBeInTheDocument()
  })

  it('rings the reply a notice links to, not its whole thread', async () => {
    mockList.mockResolvedValue([comment(1), comment(2, { parent_id: 1 }), comment(3, { parent_id: 1 })])
    renderPanel('/edit?seg=9&comment=3')

    await waitFor(() => expect(document.querySelector('[data-comment-id="3"]')).toHaveAttribute('data-attention'))
    expect(document.querySelector('[data-comment-id="2"]')).not.toHaveAttribute('data-attention')
    expect(document.querySelector('[data-thread-id="1"]')).not.toHaveAttribute('data-attention')
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\?seg=9$/))
  })

  it('opens the resolved list for a linked reply in a resolved thread', async () => {
    mockList.mockResolvedValue([comment(1, { resolved_at: '2026-11-16T11:00:00Z' }), comment(2, { parent_id: 1 })])
    renderPanel('/edit?seg=9&comment=2')

    await waitFor(() => expect(document.querySelector('[data-comment-id="2"]')).toHaveAttribute('data-attention'))
    expect(screen.getByTestId('comment-show-resolved')).toHaveAttribute('aria-expanded', 'true')
  })

  it('rings the thread when the linked reply was deleted', async () => {
    mockList.mockResolvedValue([comment(1), comment(2, { parent_id: 1, deleted: true })])
    renderPanel('/edit?seg=9&comment=2')

    await waitFor(() => expect(document.querySelector('[data-thread-id="1"]')).toHaveAttribute('data-attention'))
  })

  it('starts a thread on the selected words, and marks them while the thread is pointed at', async () => {
    const anchors = {
      get: vi.fn().mockReturnValue({ side: 'target', start: 6, end: 10, quote: 'Welt' }),
      show: vi.fn(),
    }
    mockList.mockResolvedValue([
      comment(1, { anchor_side: 'target', anchor_start: 6, anchor_end: 10, anchor_quote: 'Welt' }),
      comment(2, { anchor_side: 'source', anchor_start: 0, anchor_end: 5, anchor_quote: 'Hello' }),
    ])
    // The translation was edited since: "Welt" moved, "Hello" is still in the source.
    renderPanel('/edit', { anchors, sourceText: 'Hi world', targetText: 'Guten Tag Welt' })

    const [onTarget, onSource] = await screen.findAllByTestId('comment-thread')
    expect(within(onTarget).getByTestId('comment-anchor')).toHaveTextContent('“Welt”')
    expect(within(onTarget).queryByTestId('comment-anchor-changed')).not.toBeInTheDocument()
    fireEvent.mouseEnter(onTarget)
    expect(anchors.show).toHaveBeenLastCalledWith({ side: 'target', start: 10, end: 14 })
    fireEvent.mouseLeave(onTarget)
    expect(anchors.show).toHaveBeenLastCalledWith(null)
    // "Hello" is gone from the source: the thread says so and marks nothing.
    expect(within(onSource).getByTestId('comment-anchor-changed')).toHaveTextContent('Text changed')
    anchors.show.mockClear()
    fireEvent.mouseEnter(onSource)
    expect(anchors.show).not.toHaveBeenCalled()

    await userEvent.click(screen.getByTestId('comment-on-selection'))
    expect(screen.getByTestId('comment-pending-anchor')).toHaveTextContent('On the translation: “Welt”')
    typeIntoTiptap(screen.getByTestId('comment-input'), 'Wrong word')
    await userEvent.click(screen.getByTestId('comment-add'))
    await waitFor(() => expect(mockCreate).toHaveBeenCalledWith(5, 'Wrong word', undefined, { side: 'target', start: 6, end: 10, quote: 'Welt' }, undefined))
    await waitFor(() => expect(screen.queryByTestId('comment-pending-anchor')).not.toBeInTheDocument())
  })

  it('asks for a selection when nothing is selected', async () => {
    mockList.mockResolvedValue([])
    renderPanel('/edit', { anchors: { get: () => null, show: vi.fn() } })
    await userEvent.click(await screen.findByTestId('comment-on-selection'))
    expect(screen.queryByTestId('comment-pending-anchor')).not.toBeInTheDocument()
  })

  it('rings a second linked thread when another link arrives while the panel stays open', async () => {
    mockList.mockResolvedValue([comment(1), comment(2)])
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    let go!: NavigateFunction
    const keep = (n: NavigateFunction) => { go = n }
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/edit?seg=9&comment=1']}>
          <Routes><Route path="/edit" element={<><CommentPanel translationId={5} /><Nav onNavigate={keep} /></>} /></Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    await waitFor(() => expect(document.querySelector('[data-thread-id="1"]')).toHaveAttribute('data-attention'))

    act(() => { void go('/edit?seg=9&comment=2') })
    await waitFor(() => expect(document.querySelector('[data-thread-id="2"]')).toHaveAttribute('data-attention'))
  })

  it('rings the same thread again when its link is followed again, and drops the link each time', async () => {
    mockList.mockResolvedValue([comment(1)])
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    let go!: NavigateFunction
    const keep = (n: NavigateFunction) => { go = n }
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/edit?seg=9&comment=1']}>
          <Routes><Route path="/edit" element={<><CommentPanel translationId={5} /><Nav onNavigate={keep} /><Where /></>} /></Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const thread = () => document.querySelector('[data-thread-id="1"]') as HTMLElement
    await waitFor(() => expect(thread()).toHaveAttribute('data-attention'))
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\?seg=9$/))

    delete thread().dataset.attention
    act(() => { void go('/edit?seg=9&comment=1') })
    await waitFor(() => expect(thread()).toHaveAttribute('data-attention'))
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\?seg=9$/))
  })

  it('opens the resolved list again when a link to a resolved thread is followed after the user closed it', async () => {
    mockList.mockResolvedValue([comment(1), comment(2, { resolved_at: '2026-11-16T11:00:00Z' })])
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    let go!: NavigateFunction
    const keep = (n: NavigateFunction) => { go = n }
    render(
      <QueryClientProvider client={qc}>
        <MemoryRouter initialEntries={['/edit?seg=9&comment=2']}>
          <Routes><Route path="/edit" element={<><CommentPanel translationId={5} /><Nav onNavigate={keep} /><Where /></>} /></Routes>
        </MemoryRouter>
      </QueryClientProvider>,
    )
    const thread = () => document.querySelector('[data-thread-id="2"]') as HTMLElement | null
    await waitFor(() => expect(thread()).toHaveAttribute('data-attention'))
    await waitFor(() => expect(screen.getByTestId('where')).toHaveTextContent(/^\?seg=9$/))

    await userEvent.click(screen.getByTestId('comment-show-resolved'))
    expect(thread()).toBeNull()

    act(() => { void go('/edit?seg=9&comment=2') })
    await waitFor(() => expect(thread()).toHaveAttribute('data-attention'))
    expect(screen.getByTestId('comment-show-resolved')).toHaveAttribute('aria-expanded', 'true')
  })
})

function Nav({ onNavigate }: { onNavigate: (n: NavigateFunction) => void }) {
  onNavigate(useNavigate())
  return null
}

// Who wrote a comment: a member, the AI, or a reviewer without an account
// whose comment came in with a review file.
describe('CommentPanel authors', () => {
  it('names an external reviewer and says who imported the comment', async () => {
    mockList.mockResolvedValue([comment(1, { author_name: 'Bob', external_author: 'Anna' })])
    renderPanel()
    const author = await screen.findByText('Anna (external review)')
    expect(screen.queryByText('Bob')).toBeNull()
    await expectTooltip(author, 'Imported by Bob')
  })

  it('names the member for an ordinary comment', async () => {
    mockList.mockResolvedValue([comment(1, { author_name: 'Bob', external_author: null })])
    renderPanel()
    await expectNoTooltip(await screen.findByText('Bob'))
  })

  it('names the AI when the comment has no user', async () => {
    mockList.mockResolvedValue([comment(1, { user_id: null, author_name: null })])
    renderPanel()
    expect(await screen.findByText('AI')).toBeInTheDocument()
  })
})
