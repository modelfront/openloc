import type { ReactNode } from 'react'
import { AssistantMark } from './ModelPicker'
import { Hint } from '@/components/ui/tooltip'

/** The assistant window's frame, bottom right, shared by both panels. */
export const chatWindowClassName =
  'fixed bottom-5 right-5 z-40 flex max-h-[calc(100vh-6rem)] max-w-[calc(100vw-2.5rem)] flex-col overflow-hidden rounded-xl border border-gray-200 bg-white shadow-2xl dark:border-gray-800 dark:bg-gray-900'

/** The assistant window's title bar, shared by both panels: the assistant's
 *  mark and the title, then `children` (the actions) on the right. */
export function ChatTitleBar({ provider, children }: { provider?: string; children: ReactNode }) {
  return (
    <header className="flex h-11 shrink-0 items-center gap-1.5 border-b border-gray-200 px-3 dark:border-gray-800">
      <AssistantMark provider={provider} className="h-4 w-4 shrink-0" />
      <h2 className="truncate text-sm font-semibold text-gray-900 dark:text-gray-100">AI assistant</h2>
      <div className="ml-auto flex shrink-0 items-center gap-0.5">{children}</div>
    </header>
  )
}

/**
 * The round assistant button, bottom right: the provider's logo, or the blue
 * stars when no key is connected (`provider` unset). Shared by the real panel
 * and the demo organization's example panel.
 */
export function ChatLauncher({ provider, title, onOpen }: { provider?: string; title: string; onOpen: () => void }) {
  return (
    <Hint label={title}>
      {/* eslint-disable-next-line no-restricted-syntax -- chat launcher, not an action button */}
      <button
        data-testid="chat-launcher"
        data-guide="chat.launcher"
        aria-label={title}
        data-provider={provider}
        onClick={onOpen}
        className="fixed bottom-5 right-5 z-40 flex h-11 w-11 cursor-pointer items-center justify-center overflow-hidden rounded-full border border-gray-200 bg-white shadow-lg transition-colors hover:bg-gray-50 dark:border-gray-700 dark:bg-gray-900 dark:hover:bg-gray-800"
      >
        {/* The vendor's logo fills the button; the stars sit inside it. */}
        <AssistantMark provider={provider} className={provider ? 'size-full rounded-full' : 'h-5 w-5'} />
      </button>
    </Hint>
  )
}
