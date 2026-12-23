import { useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { getTrialAICredit, setTrialAICredit, type TrialAICredit } from '@/api/trial-ai-credit'
import { aiSetupKeys, queryKeys } from '@/lib/query-keys'
import { useMutationWithToast } from './use-mutation-with-toast'

export function useTrialAICredit(enabled = true) {
  return useQuery({ queryKey: queryKeys.trialAICredit, queryFn: getTrialAICredit, enabled })
}

/** Turns one budget of the credit on or off (owner/admin). The card and the chat's models change with it. */
export function useSetTrialAICredit() {
  const qc = useQueryClient()
  return useMutationWithToast({
    mutationFn: setTrialAICredit,
    successMessage: () => null,
    onSuccess: data => {
      qc.setQueryData(queryKeys.trialAICredit, data)
      void qc.invalidateQueries({ queryKey: queryKeys.getStarted })
      void qc.invalidateQueries({ queryKey: queryKeys.chat.models })
      void qc.invalidateQueries({ queryKey: queryKeys.chat.ready })
      for (const queryKey of aiSetupKeys) void qc.invalidateQueries({ queryKey })
    },
  })
}

/**
 * After a chat turn: a turn on the credit spends it and may use it up, so
 * what is left, the chat's models, whether the assistant can still run and
 * the Start page are read again.
 */
export function refreshTrialAICreditAfterTurn(qc: QueryClient) {
  if (!qc.getQueryData<TrialAICredit>(queryKeys.trialAICredit)?.assistant.on) return
  void qc.invalidateQueries({ queryKey: queryKeys.trialAICredit })
  void qc.invalidateQueries({ queryKey: queryKeys.getStarted })
  void qc.invalidateQueries({ queryKey: queryKeys.chat.models })
  void qc.invalidateQueries({ queryKey: queryKeys.chat.ready })
}
