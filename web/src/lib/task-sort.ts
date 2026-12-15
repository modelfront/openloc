/**
 * The order of the Tasks list: one key and a direction, in the URL's sort
 * parameter. The server sorts (the list loads in pages). A link's order wins;
 * else the order last chosen in this browser; else the default, the nearest
 * deadline first.
 */

import { TASK_SORT_KEYS, type TaskSortKey } from '../api'
import { formatSortParam, parseSortParam, type SortLevel } from './list-sort'
import { readStorage, writeStorage } from './safe-storage'

export type TaskSort = SortLevel<TaskSortKey>

export const DEFAULT_TASK_SORT: TaskSort = { key: 'deadline', desc: false }

export const TASK_SORT_LABELS: Record<TaskSortKey, string> = {
  deadline: 'Deadline',
  project: 'Project',
  words: 'Word count',
  progress: 'Progress',
  job: 'Created',
}

/** Each key's two directions in words, as they follow the key: [ascending, descending]. */
const DIRECTION_LABELS: Record<TaskSortKey, [string, string]> = {
  deadline: ['soonest first', 'latest first'],
  project: ['A to Z', 'Z to A'],
  words: ['smallest first', 'largest first'],
  progress: ['least done first', 'most done first'],
  job: ['oldest first', 'newest first'],
}

/** The direction a key starts in when picked: largest and newest first. */
const NATURAL_DESC: Record<TaskSortKey, boolean> = { deadline: false, project: false, words: true, progress: false, job: true }

export const naturalTaskSort = (key: TaskSortKey): TaskSort => ({ key, desc: NATURAL_DESC[key] })

/** Where the browser remembers the order last chosen on the Tasks page. */
export const TASK_SORT_STORAGE_KEY = 'tasks.sort'

export function parseTaskSort(params: URLSearchParams): TaskSort {
  const raw = params.get('sort') ?? readStorage(TASK_SORT_STORAGE_KEY)
  return parseSortParam(raw, TASK_SORT_KEYS, 1)[0] ?? DEFAULT_TASK_SORT
}

/** The sort parameter; null for the default, which needs none. */
export function formatTaskSort(sort: TaskSort): string | null {
  const isDefault = sort.key === DEFAULT_TASK_SORT.key && sort.desc === DEFAULT_TASK_SORT.desc
  return isDefault ? null : formatSortParam([sort])
}

/**
 * Remembers a chosen order in this browser and returns its sort parameter.
 * '' remembers the default order, so a change back to it sticks too.
 */
export function rememberTaskSort(sort: TaskSort): string | null {
  const param = formatTaskSort(sort)
  writeStorage(TASK_SORT_STORAGE_KEY, param ?? '')
  return param
}

/** The same key the other way round. */
export const reverseTaskSort = (sort: TaskSort): TaskSort => ({ key: sort.key, desc: !sort.desc })

/** "Word count, largest first". */
export const taskSortLabel = (sort: TaskSort) =>
  `${TASK_SORT_LABELS[sort.key]}, ${DIRECTION_LABELS[sort.key][sort.desc ? 1 : 0]}`
