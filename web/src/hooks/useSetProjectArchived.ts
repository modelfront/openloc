import { useQueryClient } from '@tanstack/react-query'
import { archiveProject, unarchiveProject } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import { projectCacheKeys } from '@/lib/query-invalidation'

/**
 * Archives or unarchives a project. Its jobs carry the flag that makes the
 * editor read-only, and its tasks leave or rejoin the task lists, so those
 * refresh with the project lists.
 */
export function useSetProjectArchived() {
  const queryClient = useQueryClient()
  return useMutationWithToast({
    mutationFn: ({ id, archive }: { id: number; archive: boolean }) =>
      archive ? archiveProject(id) : unarchiveProject(id),
    successMessage: (_, { archive }) => (archive ? 'Project archived' : 'Project unarchived'),
    errorMessage: ({ archive }) => (archive ? 'Could not archive the project' : 'Could not unarchive the project'),
    onSuccess: (_, { id }) => {
      for (const queryKey of [...projectCacheKeys(id), queryKeys.jobs.byProject(id), queryKeys.tasks.all]) {
        queryClient.invalidateQueries({ queryKey })
      }
    },
  })
}
