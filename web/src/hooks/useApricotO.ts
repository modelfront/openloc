import { useSyncExternalStore } from 'react'
import { getApricotO, subscribeApricotO } from '@/lib/apricot-o'

/** Whether the wordmark shows the apricot O (see lib/apricot-o.ts). */
export function useApricotO(): boolean {
  return useSyncExternalStore(subscribeApricotO, getApricotO)
}
