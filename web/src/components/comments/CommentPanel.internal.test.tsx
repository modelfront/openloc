// A vendor organization's member in the comments panel: their threads are
// internal to the vendor until shared with the client, and an internal thread
// mentions the vendor only. Sharing is for the vendor's admins and project
// managers, and for its linguists when the client allows them: a linguist
// otherwise has no way to share, and replies internally in a thread the
// client reads. A client's member sees none of this.
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { SegmentComment } from '@/api'
import CommentPanel from '../CommentPanel'
import { typeIntoTiptap } from '@/test/tiptap'
import { renderAtRoute } from '@/test/router'

const mockMe = vi.fn()
const mockList = vi.fn()
const mockCreate = vi.fn()
const mockShare = vi.fn()
const mockMentionable = vi.fn()

vi.mock('@/api', () => ({
  listComments: (...a: unknown[]) => mockList(...a),
  createComment: (...a: unknown[]) => mockCreate(...a),
  deleteComment: vi.fn(),
  setCommentThreadResolved: vi.fn(),
  shareCommentThread: (...a: unknown[]) => mockShare(...a),
  getMe: () => mockMe(),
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

const vendorMember = { id: 7, tenant_kind: 'vendor', client_org_name: 'Client Org', role: 'project_manager' }
const vendorLinguist = { ...vendorMember, role: 'linguist' }
const everyone = [{ kind: 'user', id: 42, name: 'Olga Owner' }, { kind: 'vendor', id: 3, name: 'Vendor One' }]
const vendorOnly = [{ kind: 'vendor', id: 3, name: 'Vendor One' }]

const renderPanel = () => renderAtRoute(<CommentPanel translationId={5} />, { url: '/edit', path: '/edit' })

beforeEach(() => {
  vi.clearAllMocks()
  mockMe.mockResolvedValue(vendorMember)
  mockList.mockResolvedValue([])
  mockCreate.mockResolvedValue(comment(99))
  mockShare.mockResolvedValue(undefined)
  mockMentionable.mockImplementation((_id: number, internal?: boolean) => Promise.resolve(internal ? vendorOnly : everyone))
})

describe('CommentPanel in a vendor organization', () => {
  it("starts a vendor member's thread internal, and shared only when they tick Share", async () => {
    renderPanel()
    const share = await screen.findByTestId('comment-share-new')
    expect(share).not.toBeChecked()
    expect(screen.getByLabelText('Share with Client Org')).toBe(share)

    typeIntoTiptap(screen.getByTestId('comment-input'), 'A guess, ask Vera')
    await userEvent.click(screen.getByTestId('comment-add'))
    await waitFor(() => expect(mockCreate).toHaveBeenCalledWith(5, 'A guess, ask Vera', undefined, undefined, false))

    await userEvent.click(share)
    typeIntoTiptap(screen.getByTestId('comment-input'), 'The source has a typo')
    await userEvent.click(screen.getByTestId('comment-add'))
    await waitFor(() => expect(mockCreate).toHaveBeenLastCalledWith(5, 'The source has a typo', undefined, undefined, true))
    // The next thread is internal again unless ticked again.
    await waitFor(() => expect(share).not.toBeChecked())
  })

  it('marks an internal thread and shares it with the client after a confirmation', async () => {
    mockList.mockResolvedValue([comment(1, { internal: true }), comment(2, { user_id: 8, author_name: 'Olga Owner' })])
    renderPanel()
    const threads = await screen.findAllByTestId('comment-thread')
    const [internal, visible] = threads
    expect(within(internal).getByTestId('comment-internal')).toHaveTextContent('Internal')
    expect(within(visible).queryByTestId('comment-internal')).toBeNull()
    // Only an internal thread can be shared.
    expect(within(visible).queryByTestId('comment-share')).toBeNull()

    await userEvent.click(within(internal).getByTestId('comment-share'))
    expect(await screen.findByText('Share with Client Org?')).toBeInTheDocument()
    expect(mockShare).not.toHaveBeenCalled()
    await userEvent.click(screen.getByTestId('comment-share-confirm'))
    await waitFor(() => expect(mockShare).toHaveBeenCalledWith(5, 1))
  })

  it('offers only the vendor to mention in an internal thread, and everyone in a shared one', async () => {
    mockList.mockResolvedValue([comment(1, { internal: true }), comment(2, { user_id: 8, author_name: 'Olga Owner' })])
    renderPanel()
    const [internal, visible] = await screen.findAllByTestId('comment-thread')

    await userEvent.click(within(internal).getByTestId('comment-reply'))
    typeIntoTiptap(await within(internal).findByTestId('comment-reply-input'), '@')
    const internalList = await screen.findByRole('listbox')
    await waitFor(() => expect(within(internalList).getByText('Vendor One')).toBeInTheDocument())
    expect(within(internalList).queryByText('Olga Owner')).toBeNull()
    expect(mockMentionable).toHaveBeenCalledWith(5, true)
    await userEvent.click(within(internal).getByTestId('comment-reply-cancel'))

    await userEvent.click(within(visible).getByTestId('comment-reply'))
    typeIntoTiptap(await within(visible).findByTestId('comment-reply-input'), '@')
    const visibleList = await screen.findByRole('listbox')
    await waitFor(() => expect(within(visibleList).getByText('Olga Owner')).toBeInTheDocument())
    // A project manager's reply there is the client's to read.
    expect(within(visible).queryByTestId('comment-reply-internal-hint')).toBeNull()
  })

  it("gives a linguist no way to share, and keeps their reply in a thread the client reads internal", async () => {
    mockMe.mockResolvedValue(vendorLinguist)
    mockList.mockResolvedValue([
      comment(1, { internal: true }),
      comment(4, { parent_id: 1, internal: true }),
      comment(2, { user_id: 8, author_name: 'Olga Owner' }),
      comment(3, { parent_id: 2, internal: true }),
    ])
    renderPanel()
    const [internal, visible] = await screen.findAllByTestId('comment-thread')
    expect(screen.queryByTestId('comment-share-new')).toBeNull()
    expect(within(internal).queryByTestId('comment-share')).toBeNull()
    // Their earlier reply is marked; the client's thread itself is not.
    expect(within(visible).getByTestId('comment-reply-internal')).toHaveTextContent('Internal')
    expect(within(visible).queryByTestId('comment-internal')).toBeNull()
    // In an internal thread the thread's own mark and box say it already.
    expect(within(internal).queryByTestId('comment-reply-internal')).toBeNull()
    await userEvent.click(within(internal).getByTestId('comment-reply'))
    expect(await within(internal).findByRole('textbox', { name: 'Reply internally...' })).toBeInTheDocument()
    expect(within(internal).queryByTestId('comment-reply-internal-hint')).toBeNull()
    await userEvent.click(within(internal).getByTestId('comment-reply-cancel'))

    await userEvent.click(within(visible).getByTestId('comment-reply'))
    expect(await within(visible).findByTestId('comment-reply-internal-hint')).toHaveTextContent('Only your organization reads your reply.')
    expect(within(visible).getByRole('textbox', { name: 'Reply internally...' })).toBeInTheDocument()
    typeIntoTiptap(within(visible).getByTestId('comment-reply-input'), '@')
    const list = await screen.findByRole('listbox')
    await waitFor(() => expect(within(list).getByText('Vendor One')).toBeInTheDocument())
    expect(within(list).queryByText('Olga Owner')).toBeNull()
    await userEvent.click(within(visible).getByTestId('comment-reply-cancel'))

    // A new thread is internal, and asks for no sharing.
    expect(screen.getByRole('textbox', { name: 'Add an internal comment...' })).toBe(screen.getByTestId('comment-input'))
    typeIntoTiptap(screen.getByTestId('comment-input'), 'A guess, ask Vera')
    await userEvent.click(screen.getByTestId('comment-add'))
    await waitFor(() => expect(mockCreate).toHaveBeenCalledWith(5, 'A guess, ask Vera', undefined, undefined, undefined))
  })

  it('lets a linguist share once the client allows its linguists', async () => {
    mockMe.mockResolvedValue({ ...vendorLinguist, vendor_linguist_comments: true })
    mockList.mockResolvedValue([comment(1, { internal: true }), comment(2, { user_id: 8, author_name: 'Olga Owner' })])
    renderPanel()
    const [internal, visible] = await screen.findAllByTestId('comment-thread')
    expect(screen.getByLabelText('Share with Client Org')).toBeInTheDocument()
    expect(within(internal).getByTestId('comment-share')).toBeInTheDocument()
    await userEvent.click(within(visible).getByTestId('comment-reply'))
    await within(visible).findByTestId('comment-reply-input')
    expect(within(visible).queryByTestId('comment-reply-internal-hint')).toBeNull()
  })

  it("shows a client's member no share choice and no Share button", async () => {
    mockMe.mockResolvedValue({ id: 7, tenant_kind: 'client', client_org_name: null })
    mockList.mockResolvedValue([comment(1)])
    renderPanel()
    const thread = await screen.findByTestId('comment-thread')
    expect(screen.queryByTestId('comment-share-new')).toBeNull()
    expect(within(thread).queryByTestId('comment-share')).toBeNull()
    typeIntoTiptap(screen.getByTestId('comment-input'), 'Use the glossary')
    await userEvent.click(screen.getByTestId('comment-add'))
    await waitFor(() => expect(mockCreate).toHaveBeenCalledWith(5, 'Use the glossary', undefined, undefined, undefined))
  })
})
