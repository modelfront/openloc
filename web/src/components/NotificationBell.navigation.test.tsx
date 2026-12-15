import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes, useLocation, useParams } from 'react-router-dom'
import { AttentionProvider, useAttentionTarget } from '../hooks/useAttention'
import { ORG_VENDORS_KEY } from '../pages/org/org-paths'

vi.mock('../hooks/useNotificationStream', () => ({ useNotificationStream: () => {} }))
const me = vi.hoisted(() => ({ role: 'project_manager' }))
vi.mock('../api', async () => {
  const actual = await vi.importActual<typeof import('../api')>('../api')
  return {
    ...actual,
    getUnreadCount: vi.fn().mockResolvedValue(1),
    getMe: vi.fn(() => Promise.resolve({ id: 1, role: me.role })),
    markNotificationRead: vi.fn().mockResolvedValue(undefined),
    listNotifications: vi.fn().mockResolvedValue({
      data: [{
        id: 1, event_type: 'issue_updated', subject: 'Update on your issue: Export does nothing',
        body_preview: 'Status: Needs info. Which format?', reference_type: 'issue', reference_id: 42,
        read: false, emailed: false, created_at: new Date().toISOString(),
      }, {
        id: 2, event_type: 'vendor_admin_added', subject: 'Acme Vendors has a new admin: Lina (lina@acme.test)',
        body_preview: 'Promoted by Vera.',
        reference_type: 'vendor_org', reference_id: 7,
        read: false, emailed: false, created_at: new Date().toISOString(),
      }, {
        id: 3, event_type: 'vendor_task_ready', subject: 'Ready to deliver: Translation — guide.docx (de)',
        body_preview: 'Lina completed the "Translation" step for guide.docx (de) in project Handbook. It is ready to deliver.',
        reference_type: 'job', reference_id: 9,
        read: false, emailed: false, created_at: new Date().toISOString(),
      }, {
        id: 4, event_type: 'tasks_assigned', subject: "You've been assigned 3 tasks in Handbook",
        body_preview: '3 tasks in project Handbook, ready to start now.',
        reference_type: 'project', reference_id: 5,
        read: false, emailed: false, created_at: new Date().toISOString(),
      }, {
        id: 5, event_type: 'comment_mention', subject: 'Olga mentioned you — guide.docx (de)',
        body_preview: 'Olga mentioned you in a comment on guide.docx (de) in project Handbook: @Lena please check',
        reference_type: 'job', reference_id: 9, link_path: '/projects/3/jobs/9/edit?seg=12&comment=5',
        read: false, emailed: false, created_at: new Date().toISOString(),
      }, {
        id: 5, event_type: 'vendor_task_received', subject: 'Client Org sent you 2 tasks in Handbook',
        body_preview: '2 tasks from Client Org in project Handbook wait for your answer on your Tasks page.',
        reference_type: 'project', reference_id: 18,
        read: false, emailed: false, created_at: new Date().toISOString(),
      }, {
        id: 6, event_type: 'vendor_task_declined', subject: 'Declined by Acme Vendors: Review — guide.docx (de)',
        body_preview: 'Acme Vendors declined the "Review" step. Reason: No reviewer',
        reference_type: 'project', reference_id: 18,
        read: false, emailed: false, created_at: new Date().toISOString(),
      }, {
        id: 7, event_type: 'vendor_deadline_moved', subject: 'Acme moved the deadline of 2 tasks in Handbook',
        body_preview: 'Acme set an earlier deadline on 2 tasks in project Handbook, so your due date there now matches it.',
        reference_type: 'project', reference_id: 5,
        read: false, emailed: false, created_at: new Date().toISOString(),
      }],
      cursor: 0, has_more: false,
    }),
  }
})

import NotificationBell from './NotificationBell'
import { isFollowLink } from './editor/useActiveSegmentUrl'

function ProjectRoute() {
  return <p>Project page {useParams().projectId}</p>
}

function IssueRoute() {
  return <p>Issue page {useParams().issueId}</p>
}

/** The Members tab, reduced to the section the vendor notices point at. */
function OrgRoute() {
  return (
    <>
      <p>Vendors list {useLocation().pathname}</p>
      <section data-testid="vendors-section" ref={useAttentionTarget(ORG_VENDORS_KEY)}>Vendors</section>
    </>
  )
}

function EditorRoute() {
  const { pathname, search, state } = useLocation()
  // The mark that makes an editor already open on this job follow the link.
  return <p>Editor {pathname}{search}{isFollowLink(state) ? ' (follow)' : ''}</p>
}

function renderBell() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/projects']}>
        <AttentionProvider>
          <NotificationBell />
          <Routes>
            <Route path="/projects" element={<p>Projects</p>} />
            <Route path="/issues/:issueId" element={<IssueRoute />} />
            <Route path="/org/people/vendors" element={<OrgRoute />} />
            <Route path="/tasks/ready" element={<p>Ready to deliver page</p>} />
            <Route path="/tasks" element={<p>My tasks page</p>} />
            <Route path="/projects/:projectId/jobs/:jobId/edit" element={<EditorRoute />} />
            <Route path="/tasks/answer" element={<p>To answer page</p>} />
            <Route path="/tasks" element={<p>My tasks page</p>} />
            <Route path="/projects/:projectId" element={<ProjectRoute />} />
          </Routes>
        </AttentionProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('NotificationBell', () => {
  it('opens the issue an issue notification is about', async () => {
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText('Update on your issue: Export does nothing'))
    expect(await screen.findByText('Issue page 42')).toBeInTheDocument()
  })

  it('opens the Vendors list, pointing at it, for a new vendor admin', async () => {
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText('Acme Vendors has a new admin: Lina (lina@acme.test)'))
    expect(await screen.findByText('Vendors list /org/people/vendors')).toBeInTheDocument()
    expect(screen.getByTestId('vendors-section').dataset.attention).toBe('')
  })

  it("opens the vendor's tasks ready to deliver for a hand-in", async () => {
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText('Ready to deliver: Translation — guide.docx (de)'))
    expect(await screen.findByText('Ready to deliver page')).toBeInTheDocument()
  })

  it('opens the Tasks page for several tasks assigned at once', async () => {
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText("You've been assigned 3 tasks in Handbook"))
    expect(await screen.findByText('My tasks page')).toBeInTheDocument()
  })

  it('opens the editor at the comment a mention points at', async () => {
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText('Olga mentioned you — guide.docx (de)'))
    expect(await screen.findByText('Editor /projects/3/jobs/9/edit?seg=12&comment=5 (follow)')).toBeInTheDocument()
  })

  it("opens a vendor manager's To answer tab for tasks the client sent", async () => {
    me.role = 'project_manager'
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText('Client Org sent you 2 tasks in Handbook'))
    expect(await screen.findByText('To answer page')).toBeInTheDocument()
  })

  it('opens a vendor linguist\'s own tasks for tasks a manager gave them', async () => {
    me.role = 'linguist'
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText('Client Org sent you 2 tasks in Handbook'))
    expect(await screen.findByText('My tasks page')).toBeInTheDocument()
  })

  it("opens the client's project for a vendor's decline", async () => {
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText('Declined by Acme Vendors: Review — guide.docx (de)'))
    expect(await screen.findByText('Project page 18')).toBeInTheDocument()
  })

  it("opens the vendor's project page when the client moved its deadlines", async () => {
    renderBell()
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    await userEvent.click(await screen.findByText('Acme moved the deadline of 2 tasks in Handbook'))
    expect(await screen.findByText('Project page 5')).toBeInTheDocument()
  })
})
