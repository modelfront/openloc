// Model picker for the built-in chat: current model's
// provider logo + label on a light button; dropdown lists the models this org's
// keys can reach, grouped by provider. Unselectable rows render greyed with the
// reason, so a model that exists but can't be used says why.
//
// A vendor with no key has no model rows: the list comes from each vendor's
// API, called with the org's own key. It gets one row instead, under the
// models: an owner or admin follows it to the provider's key page, everyone
// else sees it greyed.
import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ProviderIcon } from '../ai/ProviderIcon'
import { ChevronDown } from 'lucide-react'
import { Link } from 'react-router-dom'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { vendorName } from '@/components/ai/vendor-catalog'
import { assistantRowId } from '@/lib/integrations'
import { isAdminRole } from '@/lib/roles'
import { cn } from '@/lib/utils'
import { useStoredState } from '@/hooks/useStoredState'
import { readStorage } from '@/lib/safe-storage'
import { getMe, listChatModels } from '../../api'
import { queryKeys } from '../../lib/query-keys'
import { useAssistantStatus } from '@/hooks/useAssistantStatus'
import { Hint } from '@/components/ui/tooltip'
import { ChipButton } from '@/components/ui/chip'
import { useClipped } from '@/components/ui/truncated-text'

// A bare model id, not JSON.
const MODEL_STORAGE_KEY = 'openloc-chat-model'

// Must equal chat.CreditModelID (internal/chat/trial_credit.go).
const TRIAL_CREDIT_MODEL = 'trial-ai-credit'

/** The chat model the user picked last, remembered per browser; '' is the default. */
export function useStoredModel() {
  return useStoredState(MODEL_STORAGE_KEY, stored => stored ?? '', { raw: true })
}

/**
 * Provider of the currently selected chat model ("claude" until models load).
 * Shared by the chat launcher/header and the dashboard prompt cards so every
 * assistant-branded surface shows the SAME mark.
 */
export function useChatProvider(): string {
  const { data: models } = useQuery({
    queryKey: queryKeys.chat.models,
    queryFn: listChatModels,
    staleTime: 5 * 60_000,
  })
  const stored = readStorage(MODEL_STORAGE_KEY)
  const current = models?.find(m => m.id === stored) ?? models?.find(m => m.default)
  return current?.provider ?? 'claude'
}

export function ProviderLogo({ provider, className, muted }: { provider: string; className?: string; muted?: boolean }) {
  // The same badge Integrations shows for the provider: its integration's icon.
  return <ProviderIcon provider={provider} className={cn(muted && 'opacity-50 grayscale', className)} />
}

/** Three four-point stars: the assistant's own mark. */
const STARS_PATHS = [
  'M9 4 10.8 10.2 17 12 10.8 13.8 9 20 7.2 13.8 1 12 7.2 10.2Z',
  'M18 2 18.9 5.1 22 6 18.9 6.9 18 10 17.1 6.9 14 6 17.1 5.1Z',
  'M18 14 18.9 17.1 22 18 18.9 18.9 18 22 17.1 18.9 14 18 17.1 17.1Z',
]

/** The provider's logo, or the blue stars when no key is connected. */
export function AssistantMark({ provider, className }: { provider?: string; className?: string }) {
  if (provider) return <ProviderLogo provider={provider} className={className} />
  return (
    <svg data-testid="assistant-stars" viewBox="0 0 24 24" className={cn('text-blue-500', className)} fill="currentColor" aria-hidden>
      {STARS_PATHS.map(d => <path key={d} d={d} />)}
    </svg>
  )
}

interface ModelPickerProps {
  /** Currently selected model id (validated by the parent). */
  model: string
  onSelect: (model: string) => void
  disabled?: boolean
  /** Called when an "Add a key" row is followed, so the chat can close. */
  onAddKey?: () => void
}

export function ModelPicker({ model, onSelect, disabled, onAddKey }: ModelPickerProps) {
  const { data: models, isPending, isError } = useQuery({
    queryKey: queryKeys.chat.models,
    queryFn: listChatModels,
    staleTime: 5 * 60_000,
  })

  // If the stored selection is no longer selectable (key revoked, model
  // retired from the registry), snap back to the default rather than sending
  // a doomed model with every message. The default is no choice: remembered by
  // its id, the trial AI credit's model would stay picked once a key is added.
  // Beside an own key only a click moves the chat to the credit, also while
  // the key lists no models: the credit sends the chat to another provider.
  useEffect(() => {
    if (!models) return
    const current = models.find(m => m.id === model)
    if (current?.selectable) return
    const pick = models.some(m => m.default && m.selectable) ? '' : models.find(m => m.selectable && m.id !== TRIAL_CREDIT_MODEL)?.id
    if (pick !== undefined && pick !== model) onSelect(pick)
  }, [models, model, onSelect])

  const current = models?.find(m => m.id === model) ?? models?.find(m => m.default)
  const anySelectable = models?.some(m => m.selectable) ?? false
  const { data: status } = useAssistantStatus()
  const ready = status?.assistant_ready
  const keyless = status?.providers?.filter(p => !p.has_key).map(p => p.provider) ?? []
  const { data: me } = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  // Only an owner or admin can add a key, so only they get the links.
  const admin = isAdminRole(me?.role)
  const label = current?.label ?? 'Model'
  const provider = current?.provider ?? 'claude'
  // A cut name comes back in full in the tooltip.
  const { ref: labelRef, clipped, measure } = useClipped()
  const hint = ready === false ? 'No key added' : !anySelectable ? 'No model to choose' : clipped ? `${label}: choose a model` : 'Choose a model'

  return (
    <DropdownMenu>
      <Hint label={hint}>
        <DropdownMenuTrigger
          render={
            // A chip in the settings row under the message box; a long name
            // shortens before the mode chip beside it does.
            <ChipButton
              color="grey"
              fill="soft"
              disabled={disabled}
              className="min-w-0 py-1 font-normal"
              onPointerEnter={measure}
              onFocus={measure}
              data-testid="chat-model-picker"
            />
          }
        >
          {/* Stars only while no key is set; a key that lists no models keeps its greyed logo. */}
          {ready === false
            ? <AssistantMark className="h-3.5 w-3.5" />
            : <ProviderLogo provider={provider} muted={!anySelectable} className="h-3.5 w-3.5" />}
          <span ref={labelRef} className="min-w-0 truncate">{label}</span>
          <ChevronDown className="h-3 w-3 opacity-60" />
        </DropdownMenuTrigger>
      </Hint>
      <DropdownMenuContent align="start" className="w-56">
        {/* Every state that yields no rows says so. `models` is undefined while
            loading and on error, so testing only for an empty array would open
            an empty menu with no explanation. With no key at all, the
            "Add a key" rows say it. */}
        {!models?.length && ready !== false && (
          <DropdownMenuItem disabled className="text-xs opacity-50">
            {isPending
              ? 'Loading models…'
              : isError
                ? "Couldn't load models"
                : 'No models'}
          </DropdownMenuItem>
        )}
        {(models ?? []).map(m => (
          <DropdownMenuItem
            key={m.id}
            data-testid={`chat-model-${m.id}`}
            disabled={!m.selectable}
            onClick={() => onSelect(m.id)}
            className={cn('gap-2', !m.selectable && 'opacity-50')}
          >
            <ProviderLogo provider={m.provider} muted={!m.selectable} className="h-4 w-4 shrink-0" />
            <span className="flex-1 truncate">{m.label}</span>
            {m.id === current?.id && <span className="text-[10px] text-primary">current</span>}
            {!m.selectable && (
              <span className="text-[10px] text-gray-400">
                {m.connected ? 'soon' : 'no key'}
              </span>
            )}
          </DropdownMenuItem>
        ))}
        {keyless.length > 0 && models?.length ? <DropdownMenuSeparator /> : null}
        {keyless.map(p => {
          const row = (
            <>
              <ProviderLogo provider={p} muted className="h-4 w-4 shrink-0" />
              <span className="flex-1 truncate">{vendorName(p)}</span>
            </>
          )
          return admin ? (
            <DropdownMenuLinkItem
              key={p}
              data-testid={`chat-add-key-${p}`}
              render={<Link to={`/integrations/${assistantRowId(p)}`} />}
              onClick={onAddKey}
            >
              {row}
              <span className="text-[10px] text-primary">Add a key</span>
            </DropdownMenuLinkItem>
          ) : (
            <DropdownMenuItem key={p} data-testid={`chat-add-key-${p}`} disabled className="gap-2">
              {row}
              <span className="text-[10px] text-gray-400">No key</span>
            </DropdownMenuItem>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}
