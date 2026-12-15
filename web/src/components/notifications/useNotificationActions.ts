import { useNavigate } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { getMe, markAllNotificationsRead, markNotificationRead, type Notification } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { isManagerRole } from '@/lib/roles'
import { ORG_VENDORS_PATH } from '@/pages/org/org-paths'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { FOLLOW_LINK_STATE } from '@/components/editor/useActiveSegmentUrl'

/** Notices that open the project they name. */
const PROJECT_NOTICES = new Set(['vendor_task_declined', 'vendor_deadline_proposed', 'vendor_deadline_moved', 'vendor_due_soon'])

const NOTIFICATION_KEYS = [queryKeys.notifications.count, queryKeys.notifications.all]

/**
 * What the bell and the Notifications page do with a notification: `open`
 * marks it read and goes to what it is about; `markAllRead` clears them all.
 */
export function useNotificationActions() {
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const navigate = useNavigate()

  const markReadMut = useMutationWithToast({
    mutationFn: markNotificationRead,
    successMessage: () => null,
    errorMessage: 'Failed to mark as read',
    invalidateKeys: NOTIFICATION_KEYS,
  })

  const markAllMut = useMutationWithToast({
    mutationFn: markAllNotificationsRead,
    successMessage: () => null,
    errorMessage: 'Failed to mark all as read',
    invalidateKeys: NOTIFICATION_KEYS,
  })

  const open = (n: Notification) => {
    if (!n.read) markReadMut.mutate(n.id)
    // A notice that points inside a page (a comment in the editor) carries
    // its path; the server writes it, always from the app's root.
    if (n.link_path?.startsWith('/')) {
      navigate(n.link_path, { state: FOLLOW_LINK_STATE })
      return
    }
    if (n.reference_type === 'issue' && n.reference_id > 0) {
      navigate(`/issues/${n.reference_id}`)
      return
    }
    if (n.reference_type === 'vendor_org') {
      navigate(ORG_VENDORS_PATH)
      return
    }
    // A vendor's task waiting for delivery: the list its managers deliver from.
    if (n.event_type === 'vendor_task_ready') {
      navigate('/tasks/ready')
      return
    }
    // New tasks from the client wait for the vendor's managers to answer;
    // a member given several tasks finds them on their own list.
    if (n.event_type === 'vendor_task_received' || n.event_type === 'vendor_deadline_answered') {
      navigate(n.event_type === 'vendor_task_received' && isManagerRole(me?.role) ? '/tasks/answer' : '/tasks')
      return
    }
    // A vendor's decline or proposed deadline: the client's project. The
    // client's deadlines of a vendor's tasks: the vendor's project page.
    if (n.reference_type === 'project' && n.reference_id > 0 && PROJECT_NOTICES.has(n.event_type)) {
      navigate(`/projects/${n.reference_id}`)
      return
    }
    // Several tasks given at once: the person's own task list.
    if (n.event_type === 'tasks_assigned') {
      navigate('/tasks')
    }
    // A job notice has no project id to build the editor's address from, so
    // it only marks the notice read.
  }

  return { open, markAllRead: () => markAllMut.mutate() }
}
