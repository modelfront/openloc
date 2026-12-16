// Earlier conversations of the current user, newest first. Picking one
// reopens it in the panel; the trash button beside it deletes it for good.
// The trigger sits on the title bar.
import { useRef, useState } from 'react'
import { History, MessageSquare, Trash2 } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Hint } from '@/components/ui/tooltip'
import { hoverActionClass } from '@/components/list/hover-action'
import ConfirmDialog from '@/components/ConfirmDialog'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { deleteChatConversation, listChatConversations, type ChatConversation } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { formatDateTime } from '@/lib/datetime-format'
import { cn } from '@/lib/utils'

// The menu's widest, and the gap it keeps from the panel's left edge.
const MENU_WIDTH = 288
const PANEL_INSET = 8

const UNTITLED = 'Untitled conversation'

// The row paints the highlight when either of its two items has it; the
// items themselves stay transparent.
const ROW_CLASS = 'flex items-center has-[[data-highlighted]]:bg-gray-100 dark:has-[[data-highlighted]]:bg-gray-800'
const NO_ITEM_HIGHLIGHT = 'data-highlighted:bg-transparent dark:data-highlighted:bg-transparent'

export function ChatHistoryMenu({ activeId, onOpen, onDeleted, onGiveFeedback }: {
  activeId: number | undefined
  onOpen: (id: number) => void
  /** Called once a conversation is gone, so the panel can leave it if open. */
  onDeleted: (id: number) => void
  onGiveFeedback?: () => void
}) {
  const { data: conversations, isLoading } = useQuery({
    queryKey: queryKeys.chat.conversations,
    queryFn: listChatConversations,
    staleTime: 30_000,
  })
  const [deleteTarget, setDeleteTarget] = useState<ChatConversation | null>(null)
  const deleteMut = useMutationWithToast({
    mutationFn: (id: number) => deleteChatConversation(id),
    successMessage: 'Conversation deleted',
    errorMessage: 'Could not delete the conversation',
    invalidateKeys: [queryKeys.chat.conversations],
    onSuccess: (_, id) => onDeleted(id),
  })
  // The menu opens leftward from the button, which sits mid-bar: on opening it
  // takes only the room up to the panel's left edge, so it never sticks out.
  const triggerRef = useRef<HTMLButtonElement>(null)
  const [width, setWidth] = useState(MENU_WIDTH)
  const fitToPanel = (open: boolean) => {
    const trigger = triggerRef.current
    const panel = trigger?.closest('[data-chat-window]')
    if (!open || !trigger || !panel) return
    const room = trigger.getBoundingClientRect().right - panel.getBoundingClientRect().left - PANEL_INSET
    setWidth(Math.min(MENU_WIDTH, room))
  }
  return (
    <>
      <DropdownMenu onOpenChange={fitToPanel}>
        <DropdownMenuTrigger
          render={
            <Button ref={triggerRef} variant="ghost" size="icon-xs" tooltip="Chat history" data-testid="chat-history">
              <History className="h-4 w-4" />
            </Button>
          }
        />
        {/* The menu is drawn outside the panel, so it needs the panel's data-private itself: a title is what the user typed. */}
        <DropdownMenuContent data-private align="end" className="max-h-80 min-w-0 overflow-y-auto" style={{ width }}>
          {onGiveFeedback && (
            <>
              <DropdownMenuItem onClick={onGiveFeedback} data-testid="chat-menu-give-feedback">
                <MessageSquare className="h-4 w-4 shrink-0" />
                Give feedback
              </DropdownMenuItem>
              <DropdownMenuSeparator />
            </>
          )}
          {isLoading && <DropdownMenuItem disabled>Loading…</DropdownMenuItem>}
          {!isLoading && !conversations?.length && <DropdownMenuItem disabled>No earlier conversations</DropdownMenuItem>}
          {conversations?.map(c => (
            // Two menu items side by side, so the arrow keys reach the trash
            // button too: open, then delete, then the next conversation. The
            // row carries the highlight, so it reads as one line whichever
            // item has it.
            <div key={c.id} className={ROW_CLASS}>
              <DropdownMenuItem
                className={cn('min-w-0 flex-1', NO_ITEM_HIGHLIGHT)}
                data-testid={`chat-history-${c.id}`}
                onClick={() => onOpen(c.id)}
                description={`${formatDateTime(c.updated_at)}${c.id === activeId ? ' · open' : ''}`}
              >
                <span className="min-w-0 truncate">{c.title || UNTITLED}</span>
              </DropdownMenuItem>
              <Hint label="Delete conversation">
                <DropdownMenuItem
                  aria-label={`Delete conversation ${c.title || UNTITLED}`}
                  className={hoverActionClass('danger', cn('w-auto shrink-0 self-stretch px-2 data-highlighted:text-red-600 dark:data-highlighted:text-red-400', NO_ITEM_HIGHLIGHT))}
                  data-testid={`chat-history-delete-${c.id}`}
                  onClick={() => setDeleteTarget(c)}
                >
                  <Trash2 className="h-3.5 w-3.5" />
                </DropdownMenuItem>
              </Hint>
            </div>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <ConfirmDialog
        open={!!deleteTarget}
        onOpenChange={open => !open && setDeleteTarget(null)}
        title={`Delete "${deleteTarget?.title || UNTITLED}"?`}
        description="The conversation and its messages are removed for good. This cannot be undone."
        onConfirm={() => deleteTarget && deleteMut.mutate(deleteTarget.id)}
        testId="chat-history-delete-confirm"
      />
    </>
  )
}
