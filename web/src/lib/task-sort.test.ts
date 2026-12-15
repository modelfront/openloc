import { beforeEach, describe, it, expect } from 'vitest'
import {
  DEFAULT_TASK_SORT, formatTaskSort, naturalTaskSort, parseTaskSort, rememberTaskSort, reverseTaskSort, TASK_SORT_STORAGE_KEY, taskSortLabel,
} from './task-sort'

const parse = (qs: string) => parseTaskSort(new URLSearchParams(qs))

describe('task sort', () => {
  beforeEach(() => localStorage.clear())

  it('reads one key and its direction', () => {
    expect(parse('sort=-words')).toEqual({ key: 'words', desc: true })
    expect(parse('sort=project')).toEqual({ key: 'project', desc: false })
  })

  it('falls back to the default for a missing, unknown or empty key', () => {
    for (const qs of ['', 'sort=title', 'sort=', 'sort=-']) expect(parse(qs)).toEqual(DEFAULT_TASK_SORT)
  })

  it('keeps only the first of several keys, as the server takes one', () => {
    expect(parse('sort=-words,project')).toEqual({ key: 'words', desc: true })
  })

  it('writes no param for the default and round-trips the rest', () => {
    expect(formatTaskSort(DEFAULT_TASK_SORT)).toBeNull()
    expect(formatTaskSort({ key: 'deadline', desc: true })).toBe('-deadline')
    expect(parse(`sort=${formatTaskSort({ key: 'progress', desc: true })}`)).toEqual({ key: 'progress', desc: true })
  })

  it('starts word count and created at largest and newest first', () => {
    expect(naturalTaskSort('words').desc).toBe(true)
    expect(naturalTaskSort('job').desc).toBe(true)
    expect(naturalTaskSort('project').desc).toBe(false)
    expect(taskSortLabel(naturalTaskSort('job'))).toBe('Created, newest first')
  })

  it('keeps the capitals of A to Z', () => {
    expect(taskSortLabel({ key: 'project', desc: true })).toBe('Project, Z to A')
  })

  it('reverses the direction and keeps the key', () => {
    expect(reverseTaskSort({ key: 'words', desc: true })).toEqual({ key: 'words', desc: false })
  })

  it('falls back to the order remembered in this browser, and a link beats it', () => {
    rememberTaskSort({ key: 'words', desc: true })
    expect(parse('')).toEqual({ key: 'words', desc: true })
    expect(parse('sort=project')).toEqual({ key: 'project', desc: false })
  })

  it('remembers the default order too, so it overrides an older choice', () => {
    rememberTaskSort({ key: 'words', desc: true })
    expect(rememberTaskSort(DEFAULT_TASK_SORT)).toBeNull()
    expect(localStorage.getItem(TASK_SORT_STORAGE_KEY)).toBe('')
    expect(parse('')).toEqual(DEFAULT_TASK_SORT)
  })

  it('ignores a remembered value it does not know', () => {
    localStorage.setItem(TASK_SORT_STORAGE_KEY, 'title')
    expect(parse('')).toEqual(DEFAULT_TASK_SORT)
  })
})
