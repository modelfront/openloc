import { useQuery } from '@tanstack/react-query'
import { getAssistantStatus } from '@/api'
import { queryKeys } from '@/lib/query-keys'

/** Whether the assistant can run, and which providers hold a key. */
export function useAssistantStatus() {
  return useQuery({ queryKey: queryKeys.chat.ready, queryFn: getAssistantStatus })
}
