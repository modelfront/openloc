// Gallery demo for ChatBubble, ChatQuote and ChatSystemLine (DebugPage).

import { useState } from 'react'
import { Chip } from '@/components/ui/chip'
import { ChatBubble, ChatQuote, ChatSystemLine } from '@/components/ui/chat-bubble'

export function ChatBubbleDemo() {
  const [replyingTo, setReplyingTo] = useState<string | null>(null)
  return (
    <div className="max-w-xl space-y-3">
      <ChatBubble align="start" author="Sam (support team)" meta="2h ago" onReply={() => setReplyingTo('Which file did you export?')}>
        Which file did you export?
      </ChatBubble>
      <ChatBubble align="end" author="You" meta="1h ago"
        quote={<ChatQuote author="Sam (support team)" text="Which file did you export?" onOpen={() => {}} />}>
        The DOCX from the Marketing project.
      </ChatBubble>
      <ChatBubble align="start" author="Colin" meta="50m ago">Same here with a PPTX.</ChatBubble>
      <ChatSystemLine>Sam (support team) set the status to <Chip size="small" color="blue">In progress</Chip> · 40m ago</ChatSystemLine>
      <ChatBubble align="start" author="Sam (support team)" internal meta={<><Chip size="small">Internal</Chip>30m ago</>}
        quote={<ChatQuote missing />}>
        A note one side keeps to itself, answering a message that is gone.
      </ChatBubble>
      {replyingTo && <ChatQuote author="Sam (support team)" text={replyingTo} onCancel={() => setReplyingTo(null)} />}
    </div>
  )
}
