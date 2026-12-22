import type { Notification } from '@/api'
import { timeAgo } from '@/lib/time-ago'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { useClipped } from '@/components/ui/truncated-text'

const EVENT_ICONS: Record<string, string> = {
  assignment: '📋',
  assignment_upcoming: '🗓️',
  tasks_assigned: '📋',
  rejection: '↩️',
  completion: '✅',
  deadline: '⏰',
  mt_failed: '🌐',
  job_failed: '⚠️',
  issue_updated: '💬',
  issue_resolved: '✔️',
  vendor_admin_added: '🤝',
  ai_key_limit: '🔑',
  join_requested: '🙋',
  vendor_task_received: '📥',
  vendor_task_ready: '📦',
  vendor_task_declined: '🚫',
  vendor_deadline_proposed: '📅',
  vendor_deadline_answered: '📅',
  vendor_deadline_moved: '📅',
  vendor_due_soon: '⏰',
}

/** The notification's text, cut at two lines; hover shows the rest. */
export function NotificationPreview({ text }: { text: string }) {
  const { ref, clipped, measure } = useClipped<HTMLParagraphElement>(2)
  return (
    <TooltipProvider delay={200}>
      <Tooltip>
        <TooltipTrigger
          render={
            <p
              ref={ref}
              className="text-xs text-gray-500 dark:text-gray-500 mt-0.5 line-clamp-2"
              onMouseEnter={measure}
              data-testid="notification-preview"
            />
          }
        >
          {text}
        </TooltipTrigger>
        {clipped && (
          <TooltipContent side="left" className="max-w-sm whitespace-pre-wrap break-words" data-testid="notification-preview-full">
            {text}
          </TooltipContent>
        )}
      </Tooltip>
    </TooltipProvider>
  )
}

/** One notification's icon, title, detail and age; an unread one is bold and dotted. */
export function NotificationContent({ n }: { n: Notification }) {
  return (
    <div className="flex items-start gap-2">
      <span className="text-sm mt-0.5">{EVENT_ICONS[n.event_type] ?? '📌'}</span>
      <div className="flex-1 min-w-0">
        <p className={`text-sm leading-snug ${!n.read ? 'font-medium text-gray-900 dark:text-gray-100' : 'text-gray-600 dark:text-gray-400'}`}>
          {n.subject}
        </p>
        {n.body_preview && <NotificationPreview text={n.body_preview} />}
        <p className="text-[10px] text-gray-400 dark:text-gray-600 mt-1">{timeAgo(n.created_at)}</p>
      </div>
      {!n.read && (
        <span className="w-2 h-2 rounded-full bg-primary mt-1.5 flex-shrink-0" />
      )}
    </div>
  )
}
