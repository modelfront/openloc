import { createComment, deleteComment, setCommentThreadResolved, shareCommentThread } from '@/api'
import { useMutationWithToast } from '@/hooks/use-mutation-with-toast'
import { queryKeys } from '@/lib/query-keys'
import type { CommentAnchor } from '@/lib/comment-anchors'

/**
 * The writes on one segment's comments. Every one of them can change the
 * open-thread count behind the grid's comment mark and the "Commented"
 * filter, so each invalidates the counts prefix alongside the segment's list.
 * The thread itself shows the change, so none has a success toast.
 */
export function useCommentMutations(translationId: number) {
  const invalidateKeys = [queryKeys.comments.byTranslation(translationId), queryKeys.comments.allCounts]

  const create = useMutationWithToast({
    mutationFn: ({ content, parentId, anchor, share }: { content: string; parentId?: number; anchor?: CommentAnchor; share?: boolean }) =>
      createComment(translationId, content, parentId, anchor, share),
    successMessage: () => null,
    errorMessage: 'Comment failed',
    invalidateKeys,
  })
  const remove = useMutationWithToast({
    mutationFn: (commentId: number) => deleteComment(translationId, commentId),
    successMessage: () => null,
    errorMessage: 'Delete failed',
    invalidateKeys,
  })
  const setResolved = useMutationWithToast({
    mutationFn: ({ commentId, resolved }: { commentId: number; resolved: boolean }) =>
      setCommentThreadResolved(translationId, commentId, resolved),
    successMessage: () => null,
    errorMessage: 'Could not change the thread',
    invalidateKeys,
  })
  // The client reads a shared thread: it joins their open-thread count.
  const share = useMutationWithToast({
    mutationFn: (commentId: number) => shareCommentThread(translationId, commentId),
    successMessage: () => null,
    errorMessage: 'Could not share the thread',
    invalidateKeys,
  })
  return { create, remove, setResolved, share }
}

export type CommentMutations = ReturnType<typeof useCommentMutations>
