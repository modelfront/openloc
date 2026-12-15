import { useNavigate } from 'react-router-dom'
import { duplicateQAProfile } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { qaProfilePath } from '@/lib/asset-links'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'

/** Copies a QA profile with its rules, then opens the copy's page. */
export function useDuplicateQAProfile() {
  const navigate = useNavigate()
  return useMutationWithToast({
    mutationFn: (id: number) => duplicateQAProfile(id),
    successMessage: p => `Duplicated as "${p.name}"`,
    errorMessage: 'Failed to duplicate the QA profile',
    invalidateKeys: [queryKeys.qaProfiles.all],
    onSuccess: p => navigate(qaProfilePath(p.id)),
  })
}
