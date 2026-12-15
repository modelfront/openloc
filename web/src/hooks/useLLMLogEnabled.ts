import { useQuery } from '@tanstack/react-query'
import { getAppConfig } from '@/api'
import { queryKeys } from '@/lib/query-keys'

/** The server keeps an LLM call log, so the AI and MT sections show a Logs tab. */
export function useLLMLogEnabled(): boolean {
  const { data } = useQuery({ queryKey: queryKeys.docs.appConfig(), queryFn: getAppConfig, staleTime: Infinity })
  return data?.llm_log === true
}
