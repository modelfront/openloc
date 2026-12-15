import { useQuery } from '@tanstack/react-query'
import { getMe, listChatModels } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { assistantAllowed } from '@/lib/roles'

/**
 * Whether the assistant can answer: it runs for this member (see
 * assistantAllowed) and the org has a key for at least one chat model the
 * runtime supports. False while the models load, so an offer to use the
 * assistant never shows for an org that has no key.
 */
export function useChatAvailable(): boolean {
  const me = useQuery({ queryKey: queryKeys.auth.me, queryFn: getMe })
  const allowed = !me.isPending && assistantAllowed(me.data)
  const { data: models } = useQuery({
    queryKey: queryKeys.chat.models,
    queryFn: listChatModels,
    staleTime: 5 * 60_000,
    enabled: allowed,
  })
  return allowed && (models?.some(m => m.selectable) ?? false)
}
