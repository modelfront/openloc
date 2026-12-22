// Built-in AI assistant panel. Floating launcher + slide-over panel.
// Streaming text renders through the shared Markdown component (react-markdown
// → React elements, no raw HTML pass-through — the no-dangerouslySetInnerHTML
// rule holds by construction).
import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import { Minus, Send, Square, SquarePen, Maximize2, Minimize2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import {
  sendChatMessage,
  NoClaudeKeyError,
  attachmentNote,
  type ChatModelOption,
  type ChatUpload,
} from '../../api'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ModelPicker, useStoredModel } from './ModelPicker'
import { useStoredState } from '@/hooks/useStoredState'
import { getMe, listChatModels, listChatMessages } from '../../api'
import { trialCreditEndedNotice, trialCreditOffer } from '@/api/trial-ai-credit'
import { queryKeys } from '../../lib/query-keys'
import { useAssistantStatus } from '@/hooks/useAssistantStatus'
import { useCanReportIssues } from '@/hooks/useCanReportIssues'
import { isAdminRole, isVendorOrg } from '../../lib/roles'
import { CHAT_CLOSE_EVENT, CHAT_OPEN_EVENT, CHAT_PROMPT_EVENT, openChatWithPrompt, type ChatPromptDetail } from '../../lib/chat-bus'
import type { ConfirmState } from './ConfirmAction'
import { MessageBubble, type DisplayMessage } from './ChatMessageBubble'
import { ChatHistoryMenu } from './ChatHistoryMenu'
import { ModePicker } from './ModePicker'
import { ChatAttachButton, ChatAttachmentChips, MAX_CHAT_ATTACHMENTS, useChatUploads } from './ChatAttachments'
import { useFileDrop } from '@/hooks/useFileDrop'
import { useMediaQuery } from '@/hooks/useMediaQuery'
import { refreshTrialAICreditAfterTurn, useTrialAICredit } from '@/hooks/useTrialAICredit'
import { FileDropOverlay } from '@/components/ui/file-drop-overlay'
import { VerticalDivider } from '@/components/ui/vertical-divider'
import { useChatPanelSize } from './useChatPanelSize'
import { hasWaitingPlainDraft, loadActiveConversation, saveActiveConversation, toDisplayMessages, withConfirmRequest } from './chat-history'
import { ApiError } from '../../api/request'
import { visibleAnchors } from '../../lib/guide'
import { clearHeldRecording } from '../../lib/watch-recording'
import { handleClientAction } from './chat-actions'
import { reportSendFailure } from './chat-send-failure'
import { siteLink, useAppConfig } from '@/pages/docs/DocsHost'
import { ChatReplies } from './ChatReplies'
import { ChatEmptyState } from './ChatEmptyState'
import { FEEDBACK_PROMPT } from './chat-starters'
import { ChatLauncher, ChatTitleBar, chatWindowClassName } from './ChatLauncher'
import { drivesChat, vendorName } from '@/components/ai/vendor-catalog'
import { assistantRowId, TRIAL_CREDIT_PATH } from '@/lib/integrations'
import { withArticle } from '@/lib/plural'
import { isComposingKey } from '@/lib/ime'
import { Hint } from '@/components/ui/tooltip'




// Not 'openloc-chat-provider': browsers still hold that key with providers that had no key.
const PROVIDER_STORAGE_KEY = 'openloc-chat-key-provider'

/** A prompt card's prefill; a new seq applies it again. */
interface PendingPrompt { text?: string; hint?: string; allowWrites?: boolean; seq: number }

export function ChatPanel() {
  // Three states. minimized (the X button) keeps the window MOUNTED but
  // hidden, so history, the conversation thread and even an in-flight stream
  // survive and the user pops back into the same conversation. closed
  // unmounts it; only the no-key message's Integrations link does that.
  const [state, setState] = useState<'closed' | 'open' | 'minimized'>('closed')
  const queryClient = useQueryClient()
  // Model selection lives HERE, not in the window: the launcher must show the
  // current provider's logo even while the window is minimized or closed.
  const [model, setModel] = useStoredModel()
  const { data: models } = useQuery({
    queryKey: queryKeys.chat.models,
    queryFn: listChatModels,
    staleTime: 5 * 60_000,
  })
  const current = models?.find(m => m.id === model) ?? models?.find(m => m.default)
  // The provider of the last model with a key, so the no-key message names it
  // once the key is gone. Empty when no key was used in this browser.
  const [lastProvider, setLastProvider] = useStoredState<string>(PROVIDER_STORAGE_KEY, stored => (stored && drivesChat(stored) ? stored : ''), { raw: true })
  const keyProvider = current?.connected ? current.provider : lastProvider
  useEffect(() => {
    if (keyProvider) setLastProvider(keyProvider)
  }, [keyProvider, setLastProvider])
  const provider = current?.provider ?? (lastProvider || 'claude')
  // The server's answer, not the model rows: a key that lists no models still answers.
  const ready = useAssistantStatus().data?.assistant_ready
  const keyless = ready === false
  // Prompt cards (chat-bus): open the window with the prompt prefilled. The
  // seq makes consecutive clicks of the SAME card re-apply the prefill.
  const [pendingPrompt, setPendingPrompt] = useState<PendingPrompt | null>(null)
  useEffect(() => {
    const onPrompt = (e: Event) => {
      const detail = (e as CustomEvent<ChatPromptDetail>).detail
      if (!detail?.prompt && !detail?.hint) return
      setPendingPrompt(prev => ({ text: detail.prompt, hint: detail.hint, allowWrites: detail.allowWrites, seq: (prev?.seq ?? 0) + 1 }))
      setState('open')
    }
    // A guided tour opens the panel to point at something inside it.
    const onOpen = () => setState('open')
    // Minimized, not closed: the conversation stays.
    const onClose = () => setState(s => (s === 'open' ? 'minimized' : s))
    window.addEventListener(CHAT_PROMPT_EVENT, onPrompt)
    window.addEventListener(CHAT_OPEN_EVENT, onOpen)
    window.addEventListener(CHAT_CLOSE_EVENT, onClose)
    return () => {
      window.removeEventListener(CHAT_PROMPT_EVENT, onPrompt)
      window.removeEventListener(CHAT_OPEN_EVENT, onOpen)
      window.removeEventListener(CHAT_CLOSE_EVENT, onClose)
    }
  }, [])
  // However the window opens (button, prompt card, tour): a key added
  // elsewhere since the answer came in shows, so ask again.
  useEffect(() => {
    if (state === 'open' && keyless) void queryClient.invalidateQueries({ queryKey: queryKeys.chat.ready })
  }, [state, keyless, queryClient])

  return (
    <>
      {/* Launcher — fixed so it survives page scrolling and route changes. */}
      {state !== 'open' && (
        <ChatLauncher
          provider={keyless ? undefined : provider}
          title={state === 'minimized' ? 'Continue the conversation' : 'Ask the assistant'}
          onOpen={() => setState('open')}
        />
      )}
      {state !== 'closed' && (
        <ChatWindow
          hidden={state === 'minimized'}
          pendingPrompt={pendingPrompt}
          model={model}
          onSelectModel={setModel}
          provider={provider}
          keyProvider={keyProvider}
          keyless={keyless}
          onMinimize={() => setState('minimized')}
          onClose={() => {
            // The next window starts empty, not with the last prefill.
            setPendingPrompt(null)
            setState('closed')
          }}
        />
      )}
    </>
  )
}

// Watchdog budget: the backend pings every 25s, so 60s of total silence means
// the stream is dead (LB cut it, network dropped), not slow.
const STALL_TIMEOUT_MS = 60_000
// A broken answer's reply button. The question is already saved in the
// conversation, so this short message is enough for the assistant to answer it.
const RETRY_REPLY = 'Try again'

function ChatWindow({ hidden, pendingPrompt, model, onSelectModel, provider, keyProvider, keyless, onMinimize, onClose }: { hidden: boolean; pendingPrompt: PendingPrompt | null; model: string; onSelectModel: (m: string) => void; provider: string; keyProvider: string; keyless: boolean; onMinimize: () => void; onClose: () => void }) {
  const [messages, setMessages] = useState<DisplayMessage[]>([])
  const [input, setInput] = useState('')
  // A phone keyboard has no Shift+Enter, so on a touch screen Enter adds a
  // line and the Send button sends.
  const touchScreen = useMediaQuery('(pointer: coarse)')
  const [attachments, setAttachments] = useState<ChatUpload[]>([])
  const addAttachment = useCallback((u: ChatUpload) => setAttachments(prev => [...prev, u]), [])
  const uploads = useChatUploads(attachments, addAttachment)
  const uploading = uploads.progress !== null
  // suggest_replies buttons shown above the input when no highlight card
  // is showing them.
  const [replies, setReplies] = useState<string[]>([])
  // suggest_models buttons: a smarter model for an issue report.
  const [modelOffer, setModelOffer] = useState<ChatModelOption[]>([])
  const [streaming, setStreaming] = useState(false)
  // No key: none connected (the model list), or the server said so on send.
  const [keyRefused, setKeyRefused] = useState(false)
  const noKey = keyless || keyRefused
  // Why there is no key to use: the trial AI credit is used up or ended.
  const [keyNotice, setKeyNotice] = useState<string>()
  const credit = useTrialAICredit()
  const notice = keyNotice ?? (keyless ? trialCreditEndedNotice(credit.data) : undefined)
  // The trial AI credit is offered and off: turning it on is the way in.
  const offer = !notice && keyless ? trialCreditOffer(credit.data) : undefined
  // The provider logo once a key answers, else the assistant's own stars.
  const mark = noKey ? undefined : provider
  // Seconds since the turn started; drives the "Working… Ns" indicator shown
  // when a multi-tool answer runs long.
  const [elapsed, setElapsed] = useState(0)
  const { size, onResizeStart, enlarged, toggleEnlarged } = useChatPanelSize()
  // Write mode: per-message consent, default read-only. Persisted so
  // a user who works in write mode isn't re-opted-out on every panel open.
  // Stored as a bare `write` / `read`.
  const [mode, setStoredMode] = useStoredState('openloc-chat-mode', stored => (stored === 'write' ? 'write' : 'read'), { raw: true })
  const allowWrites = mode === 'write'
  const setMode = (write: boolean) => setStoredMode(write ? 'write' : 'read')
  const location = useLocation()
  const navigate = useNavigate()
  // The send callback captures state at click time; the ref keeps the path
  // current so a message sent after navigating carries the NEW page.
  const pathRef = useRef(location.pathname)
  pathRef.current = location.pathname
  const queryClient = useQueryClient()
  const { data: appConfig } = useAppConfig()
  const lastAliveRef = useRef(0)
  // The open conversation: a ref for the stream callbacks, state for the
  // history menu, and localStorage so a page refresh reopens it.
  const conversationIdRef = useRef<number | undefined>(undefined)
  const [conversationId, setConversationIdState] = useState<number | undefined>(undefined)
  const setConversation = useCallback((id: number | undefined) => {
    conversationIdRef.current = id
    setConversationIdState(id)
    saveActiveConversation(id)
  }, [])
  const abortRef = useRef<AbortController | null>(null)
  // What a Try again after a cut may do: in write mode a tool that started may
  // have changed data the conversation never recorded, so it is not offered;
  // a screenshot the cut message carried goes again.
  const retryRef = useRef<{ safe: boolean; screenshotUploadId?: string }>({ safe: false })
  const offerRetry = useCallback(() => {
    if (retryRef.current.safe) setReplies([RETRY_REPLY])
  }, [])
  const scrollRef = useRef<HTMLDivElement>(null)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  // Prompt-card prefill (chat-bus). A prompt replaces the draft (the click IS
  // the user choosing it); a hint only greys the placeholder — nothing
  // sendable is inserted. Never auto-sends either way.
  const [hint, setHint] = useState('')
  useEffect(() => {
    if (!pendingPrompt) return
    if (pendingPrompt.text) setInput(pendingPrompt.text)
    if (pendingPrompt.hint) {
      setInput('')
      setHint(pendingPrompt.hint)
    }
    if (pendingPrompt.allowWrites) setStoredMode('write')
    inputRef.current?.focus()
  }, [pendingPrompt, setStoredMode])

  // Follow the stream. Property assignment, not scrollTo(): jsdom implements
  // the former but throws on the latter (see testing.md jsdom-gap patterns).
  useEffect(() => {
    const el = scrollRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [messages])

  // Cancel an in-flight turn when the panel unmounts.
  useEffect(() => () => abortRef.current?.abort(), [])

  const patchLast = useCallback((patch: (m: DisplayMessage) => DisplayMessage) => {
    setMessages(prev => {
      if (prev.length === 0) return prev
      const next = prev.slice()
      next[next.length - 1] = patch(next[next.length - 1])
      return next
    })
  }, [])

  // While streaming: tick the elapsed counter and watch for a dead stream.
  // The backend pings every 25s even when the model is silently generating,
  // so "no bytes for 60s" is a verdict, not impatience — abort and say so
  // rather than leaving the panel frozen.
  useEffect(() => {
    if (!streaming) return
    const startedAt = Date.now()
    lastAliveRef.current = startedAt
    setElapsed(0)
    const timer = setInterval(() => {
      setElapsed(Math.floor((Date.now() - startedAt) / 1000))
      if (Date.now() - lastAliveRef.current > STALL_TIMEOUT_MS) {
        patchLast(m => ({
          ...m,
          error: 'The connection went quiet and was closed. Try again.',
          runningTool: undefined,
        }))
        offerRetry()
        abortRef.current?.abort()
      }
    }, 1000)
    return () => clearInterval(timer)
  }, [streaming, patchLast, offerRetry])

  // text overrides the input box (an example question from the empty state,
  // the answer to an ask); a screenshot the user approved goes with it, and
  // a model picked with the message runs it without waiting for the state.
  // Resolves to whether the assistant answered.
  const send = useCallback(async (text?: string, extra?: { screenshotUploadId?: string; model?: string }): Promise<boolean> => {
    const typed = (text ?? input).trim()
    // While files upload the message box waits, so a batch never splits across
    // two messages; a button's answer goes now and leaves the files for later.
    if (uploading && text === undefined) return false
    const files = uploading ? [] : attachments
    if ((!typed && files.length === 0) || streaming) return false
    let answered = false
    const message = [typed, ...files.map(attachmentNote)].filter(Boolean).join('\n\n')
    setInput('')
    if (!uploading) setAttachments([])
    setReplies([])
    setModelOffer([])
    retryRef.current = { safe: true, screenshotUploadId: extra?.screenshotUploadId }
    setStreaming(true)
    setMessages(prev => [
      ...prev,
      { role: 'user', content: message, toolCalls: [], charts: [], confirmations: [] },
      { role: 'assistant', content: '', toolCalls: [], charts: [], confirmations: [] },
    ])

    const controller = new AbortController()
    abortRef.current = controller
    let wrote = false
    try {
      await sendChatMessage(
        {
          conversation_id: conversationIdRef.current, message, model: extra?.model ?? (model || undefined), allow_writes: allowWrites || undefined,
          page_path: pathRef.current, visible_anchors: visibleAnchors(), screenshot_upload_id: extra?.screenshotUploadId,
          plain_draft_waiting: hasWaitingPlainDraft(messages) || undefined,
        },
        {
          onText: delta => patchLast(m => ({ ...m, content: m.content + delta })),
          onToolStart: tool => {
            if (allowWrites) retryRef.current.safe = false
            patchLast(m => ({ ...m, runningTool: tool }))
          },
          onToolEnd: (tool, ok, toolWrote) => {
            patchLast(m => ({
              ...m,
              runningTool: undefined,
              toolCalls: [...m.toolCalls, { name: tool, ok }],
            }))
            if (toolWrote) wrote = true
          },
          onDone: info => {
            answered = true
            setConversation(info.conversation_id)
            void queryClient.invalidateQueries({ queryKey: queryKeys.chat.conversations })
          },
          onStart: info => setConversation(info.conversation_id),
          onError: (error, opts) => {
            patchLast(m => ({ ...m, error, runningTool: undefined }))
            if (opts?.interrupted) offerRetry()
          },
          onAlive: () => {
            lastAliveRef.current = Date.now()
          },
          onConfirmRequired: request => setMessages(prev => withConfirmRequest(prev, request)),
          onClientAction: (action, payload) =>
            handleClientAction(action, payload, {
              navigate,
              docsLink: path => siteLink(appConfig, path),
              queryClient,
              minimize: onMinimize,
              patchLast,
              send: text => void sendRef.current(text),
              showReplies: setReplies,
              showModelOffer: setModelOffer,
            }),
        },
        controller.signal,
      )
    } catch (err) {
      if (err instanceof NoClaudeKeyError) {
        setKeyRefused(true)
        setKeyNotice(err.notice)
        // The model list said a key was there: read it, and the bar's answer, again.
        void queryClient.invalidateQueries({ queryKey: queryKeys.chat.models })
        void queryClient.invalidateQueries({ queryKey: queryKeys.chat.ready })
        // Drop the placeholder pair — nothing was answered.
        setMessages(prev => prev.slice(0, -2))
      } else if ((err as Error)?.name !== 'AbortError') {
        const error = reportSendFailure(err)
        patchLast(m => ({ ...m, error, runningTool: undefined }))
      }
    } finally {
      setStreaming(false)
      abortRef.current = null
      // A write tool can change any entity; refetch what is on screen.
      if (wrote) void queryClient.invalidateQueries()
      else refreshTrialAICreditAfterTurn(queryClient)
    }
    return answered
  }, [input, attachments, messages, streaming, uploading, model, allowWrites, navigate, patchLast, onMinimize, setConversation, queryClient, appConfig, offerRetry])

  // Reply buttons outlive the render that created them (the highlight card
  // calls back later), so they go through the current send.
  const sendRef = useRef(send)
  sendRef.current = send

  const stop = useCallback(() => abortRef.current?.abort(), [])

  // A model button switches the chat's model like the picker does, and sends
  // the choice on that model; Keep sends it on the model the chat runs on.
  const pickModel = (label: string) => {
    const option = modelOffer.find(o => o.label === label)
    if (!option) return
    if (option.keep) {
      void send(option.reply)
      return
    }
    onSelectModel(option.id)
    void send(option.reply, { model: option.id })
  }

  const getConversationId = useCallback(() => conversationIdRef.current, [])
  const setConfirmState = useCallback((msgIndex: number, confirmIndex: number, state: ConfirmState) => {
    setMessages(prev =>
      prev.map((m, i) =>
        i !== msgIndex
          ? m
          : { ...m, confirmations: m.confirmations.map((c, j) => (j === confirmIndex ? { ...c, state } : c)) },
      ),
    )
  }, [])

  // A recording belongs to the conversation that asked for it: another
  // conversation's report never takes it.
  const reset = useCallback(() => {
    abortRef.current?.abort()
    clearHeldRecording()
    setConversation(undefined)
    setMessages([])
  }, [setConversation])

  const openConversation = useCallback(async (id: number) => {
    abortRef.current?.abort()
    clearHeldRecording()
    try {
      const rows = await listChatMessages(id)
      setConversation(id)
      setMessages(toDisplayMessages(rows))
    } catch (err) {
      // Deleted, or saved by another account on this browser: start fresh.
      if (err instanceof ApiError && err.status === 404) {
        setConversation(undefined)
        return
      }
      setMessages([{
        role: 'assistant', content: '', toolCalls: [], charts: [], confirmations: [],
        error: 'The conversation could not be loaded. Try again.',
      }])
    }
  }, [setConversation])

  // Reopen the conversation that was open before a page refresh.
  useEffect(() => {
    const saved = loadActiveConversation()
    if (saved !== undefined) void openConversation(saved)
  }, [openConversation])

  // A vendor org has no import tools, so nothing to attach; a screenshot
  // for an issue report comes through its own request card.
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const vendor = isVendorOrg(me)
  const canReport = useCanReportIssues()
  // From the history menu: a message half typed during a conversation stays.
  const startFeedback = () => openChatWithPrompt(input.startsWith(FEEDBACK_PROMPT.trimEnd()) ? input : FEEDBACK_PROMPT + input)
  const drop = useFileDrop(files => void uploads.add(files), streaming || noKey || vendor)
  const canSend = (input.trim() !== '' || attachments.length > 0) && !uploading
  // Only the newest ask takes an answer: an older card would send its
  // screenshot as the answer to a question the assistant no longer asks.
  const lastAskIndex = messages.reduce((last, m, i) => (m.ask ? i : last), -1)

  return (
    <div
      data-testid="chat-panel"
      data-chat-window
      // Minimized: display:none INLINE, not a class — an inline style can't
      // lose a specificity fight with the `flex` class, and jsdom (which loads
      // no Tailwind CSS) can still see it in tests.
      style={{ width: size.w, height: size.h, display: hidden ? 'none' : undefined }}
      className={chatWindowClassName}
      // A screenshot for the assistant shows the page, not the conversation,
      // and the trail and a recording keep nothing typed or clicked in it.
      data-screenshot="exclude"
      data-private
      {...drop.handlers}
    >
      <FileDropOverlay show={drop.dragging} label="Drop files to attach" hint={`Up to ${MAX_CHAT_ATTACHMENTS} files per message`} />
      {/* Resize grip — top-left corner, the only corner not pinned to the
          viewport edge. A 16px hit area around a 14px triangle that starts at
          the corner, so the panel's rounding trims its outer edge along the
          curve; drawn inset, it would lose its tip to that curve. */}
      <Hint label="Drag to resize">
        <div
          data-testid="chat-resize-handle"
          onPointerDown={onResizeStart}
          className="group absolute left-0 top-0 z-10 h-4 w-4 cursor-nwse-resize"
        >
          <svg viewBox="0 0 16 16" className="block h-3.5 w-3.5 text-gray-400 group-hover:text-gray-600 dark:text-gray-700 dark:group-hover:text-gray-500">
            <path d="M0 0 L16 0 L0 16 Z" fill="currentColor" />
          </svg>
        </div>
      </Hint>
      {/* Chat actions, then the window's own buttons. Minimize only hides the
          window: the conversation stays, and New chat starts a fresh one. */}
      <ChatTitleBar provider={mark}>
        <ChatHistoryMenu
          activeId={conversationId}
          onOpen={id => void openConversation(id)}
          // Deleting the open conversation leaves it, like New chat.
          onDeleted={id => { if (id === conversationId) reset() }}
          onGiveFeedback={canReport && !noKey ? startFeedback : undefined}
        />
        <Button variant="ghost" size="icon-xs" onClick={reset} tooltip="New chat" data-testid="chat-new">
          <SquarePen className="h-4 w-4" />
        </Button>
        <VerticalDivider className="mx-1" />
        <Button variant="ghost" size="icon-xs" onClick={toggleEnlarged} tooltip={enlarged ? 'Restore size' : 'Expand'} data-testid="chat-enlarge">
          {enlarged ? <Minimize2 className="h-4 w-4" /> : <Maximize2 className="h-4 w-4" />}
        </Button>
        <Button variant="ghost" size="icon-xs" onClick={onMinimize} tooltip="Minimize" data-testid="chat-minimize">
          <Minus className="h-4 w-4" />
        </Button>
      </ChatTitleBar>

      <div ref={scrollRef} className="flex-1 space-y-3 overflow-y-auto p-3" data-testid="chat-messages" data-guide="chat.messages">
        {noKey ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 text-center text-sm text-gray-500 dark:text-gray-400">
            {/* Only an owner or admin can add a key, so only they get the link. */}
            {isAdminRole(me?.role) ? (
              <>
                <p>{offer || notice || `You haven't added ${keyProvider ? withArticle(vendorName(keyProvider)) : 'an AI'} key.`}</p>
                <Button variant="outline" size="sm" nativeButton={false} render={<Link to={offer ? TRIAL_CREDIT_PATH : `/integrations/${assistantRowId(keyProvider || provider)}`} />} onClick={onClose}>
                  {offer ? 'Set up the assistant' : notice ? 'Add your own key' : 'Add a key'}
                </Button>
              </>
            ) : (
              <>
                <p>{notice || `Your organization has no ${keyProvider ? vendorName(keyProvider) : 'AI'} key.`}</p>
                <p>{offer ? 'Ask an owner or admin to turn on the trial AI credit or add a key.' : 'Ask an owner or admin to add one.'}</p>
              </>
            )}
          </div>
        ) : messages.length === 0 ? (
          <ChatEmptyState provider={mark} onAsk={text => void send(text)} />
        ) : (
          messages.map((m, i) => (
            <MessageBubble
              key={i}
              message={m}
              working={streaming && i === messages.length - 1}
              answering={streaming}
              replaced={i < lastAskIndex}
              elapsed={elapsed}
              getConversationId={getConversationId}
              onConfirmState={(ci, state) => setConfirmState(i, ci, state)}
              onSend={(text, extra) => sendRef.current(text, extra)}
            />
          ))
        )}
      </div>

      <footer className="shrink-0 border-t border-gray-200 p-2 dark:border-gray-800">
        {!streaming && (modelOffer.length > 0
          ? <ChatReplies replies={modelOffer.map(o => o.label)} onPick={pickModel} />
          : <ChatReplies replies={replies} onPick={r => void send(r, r === RETRY_REPLY ? { screenshotUploadId: retryRef.current.screenshotUploadId } : undefined)} />)}
        <ChatAttachmentChips
          attachments={attachments}
          onRemove={id => setAttachments(prev => prev.filter(a => a.id !== id))}
        />
        <Textarea
          ref={inputRef}
          data-testid="chat-input"
          value={input}
          onChange={e => setInput(e.target.value)}
          onKeyDown={e => {
            if (e.key === 'Enter' && !e.shiftKey && !touchScreen && !isComposingKey(e)) {
              e.preventDefault()
              void send()
            }
          }}
          placeholder={hint || 'Ask something…'}
          rows={1}
          disabled={noKey}
          className="px-1.5"
          inputClassName="min-h-5 max-h-28 resize-none px-1"
          action={
            <>
              {!vendor && (
                <ChatAttachButton
                  onPick={files => void uploads.add(files)}
                  progress={uploads.progress}
                  full={attachments.length >= MAX_CHAT_ATTACHMENTS}
                  disabled={streaming || noKey}
                />
              )}
              {streaming ? (
                <Button variant="ghost" size="icon-sm" color="muted" hoverColor="muted"
                  onClick={stop}
                  tooltip="Stop"
                  data-testid="chat-stop"
                >
                  <Square className="size-3.5" />
                </Button>
              ) : (
                // Empty box: a plain grey icon like its neighbours, not a faded
                // primary button (which reads as broken). send() ignores an empty
                // box, so the button stays clickable and says so via aria-disabled.
                <Button
                  size="icon-sm"
                  variant={canSend ? 'default' : 'ghost'}
                  color={canSend ? undefined : 'muted'}
                  onClick={() => void send()}
                  disabled={noKey}
                  aria-disabled={!canSend || noKey}
                  tooltip={uploading ? 'Wait until the files are uploaded' : canSend ? 'Send' : 'Type a message to send'}
                  data-testid="chat-send"
                >
                  <Send className="size-3.5" />
                </Button>
              )}
            </>
          }
        />
        {/* Conversation settings under the message box: model, then mode. */}
        <div className="mt-1 flex min-w-0 items-center justify-end gap-1">
          <ModelPicker model={model} onSelect={onSelectModel} disabled={streaming} onAddKey={onClose} />
          <ModePicker allowWrites={allowWrites} onChange={setMode} disabled={streaming} />
        </div>
      </footer>
    </div>
  )
}


