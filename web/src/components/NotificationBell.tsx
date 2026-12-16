import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { getUnreadCount, listNotifications, type Notification } from '../api'
import { queryKeys } from '../lib/query-keys'
import { useNotificationStream } from '../hooks/useNotificationStream'
import { headerControlHover } from './layout/header-styles'
import { NotificationContent } from './notifications/NotificationContent'
import { useNotificationActions } from './notifications/useNotificationActions'
import { TextLink } from '@/components/ui/text-link'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Badge } from '@/components/ui/badge'
import { Bell } from 'lucide-react'
import { Hint } from '@/components/ui/tooltip'

const PANEL_SIZE = 10

/**
 * The panel's rows: unread first, then read, newest first in each group.
 * Unread ones come from their own list, so one older than the newest ten
 * still shows.
 */
async function listPanelNotifications(): Promise<Notification[]> {
  const [unread, recent] = await Promise.all([
    listNotifications({ unread: true, limit: PANEL_SIZE }),
    listNotifications({ limit: PANEL_SIZE }),
  ])
  const read = recent.data.filter(n => n.read)
  return [...unread.data, ...read].slice(0, PANEL_SIZE)
}

export default function NotificationBell() {
  const [open, setOpen] = useState(false)
  const actions = useNotificationActions()

  // Live SSE delivery + cross-tab BroadcastChannel. SSE invalidates the count
  // query the instant a notification lands; the 60s poll below is the
  // fallback.
  useNotificationStream()

  const { data: count = 0 } = useQuery({
    queryKey: queryKeys.notifications.count,
    queryFn: getUnreadCount,
    refetchInterval: 60000, // 60s polling fallback when SSE is down
  })

  const { data: notifs } = useQuery({
    queryKey: queryKeys.notifications.all,
    queryFn: listPanelNotifications,
    enabled: open,
  })

  const handleClick = (n: Notification) => {
    setOpen(false)
    actions.open(n)
  }

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <Hint label="Notifications">
        <PopoverTrigger
          aria-label="Notifications"
          className={`relative p-1.5 text-gray-500 dark:text-gray-400 ${headerControlHover}`}
        >
          <Bell className="size-4.5" />
          {/* The bell's click area is padded, so its count sits inside the corner. */}
          {count > 0 && (
            <Badge variant="count" pinned className="-top-0.5 -right-0.5">
              {count > 99 ? '99+' : count}
            </Badge>
          )}
        </PopoverTrigger>
      </Hint>

      <PopoverContent align="end" className="w-80 gap-0 overflow-hidden p-0" data-testid="notification-menu">
        <div className="flex items-center justify-between px-3 py-2 border-b border-gray-100 dark:border-gray-800">
          <span className="text-sm font-semibold text-gray-700 dark:text-gray-200">Notifications</span>
          {count > 0 && (
            <TextLink className="text-xs" onClick={actions.markAllRead}>
              Mark all read
            </TextLink>
          )}
        </div>

        <div className="max-h-80 overflow-y-auto">
          {!notifs?.length ? (
            <p className="text-sm text-gray-400 dark:text-gray-500 text-center py-6">No notifications</p>
          ) : (
            notifs.map(n => (
              // eslint-disable-next-line no-restricted-syntax -- notification row target, not an action button
              <button
                key={n.id}
                data-private="a notification"
                onClick={() => handleClick(n)}
                className={`w-full text-left px-3 py-2.5 border-b border-gray-50 dark:border-gray-800 last:border-b-0 hover:bg-gray-50 dark:hover:bg-gray-800 transition-colors ${
                  !n.read ? 'bg-primary/10' : ''
                }`}
              >
                <NotificationContent n={n} />
              </button>
            ))
          )}
        </div>

        <div className="px-3 py-2 border-t border-gray-100 dark:border-gray-800 text-center">
          <TextLink to="/notifications" className="text-xs" onClick={() => setOpen(false)}>
            See all
          </TextLink>
        </div>
      </PopoverContent>
    </Popover>
  )
}
