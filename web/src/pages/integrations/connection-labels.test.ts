import { describe, it, expect } from 'vitest'
import {
  connectionStatus, runStatusChip, shortVersion, syncIntervalLabel, syncIntervalOptions,
  syncRunSummary, syncScheduleText, RUN_KIND_LABELS,
} from './connection-labels'

describe('syncIntervalLabel', () => {
  it.each([
    [0, 'Only when I press Sync now'],
    [15, 'Every 15 minutes'],
    [60, 'Every hour'],
    [360, 'Every 6 hours'],
    [1440, 'Every day'],
    [2880, 'Every 2 days'],
    [90, 'Every 90 minutes'],
    [1, 'Every minute'],
  ])('%i minutes reads "%s"', (minutes, label) => {
    expect(syncIntervalLabel(minutes)).toBe(label)
  })
})

describe('syncScheduleText', () => {
  it('words a schedule as a status line', () => {
    expect(syncScheduleText(60)).toBe('Syncs every hour')
    expect(syncScheduleText(0)).toBe('Syncs on request')
  })
})

describe('syncIntervalOptions', () => {
  it('offers the presets in order', () => {
    expect(syncIntervalOptions().map(o => o.value)).toEqual(['0', '15', '60', '360', '1440'])
  })

  it('keeps a saved schedule that is not a preset, so the picker can show it', () => {
    const opts = syncIntervalOptions(30)
    expect(opts.map(o => o.value)).toEqual(['0', '15', '30', '60', '360', '1440'])
    expect(opts.find(o => o.value === '30')?.label).toBe('Every 30 minutes')
  })

  it('does not list a preset twice', () => {
    expect(syncIntervalOptions(60)).toHaveLength(5)
  })
})

describe('connectionStatus', () => {
  it('is active when the connector is there and the last sync worked', () => {
    expect(connectionStatus({ available: true, last_error: '', sign_in_lost: false })).toEqual({ label: 'Active', color: 'green' })
  })

  it('is red after a failed sync', () => {
    expect(connectionStatus({ available: true, last_error: 'Bad token', sign_in_lost: false })).toEqual({ label: 'Last sync failed', color: 'red' })
  })

  it('names a lost sign-in over the failed sync it causes', () => {
    expect(connectionStatus({ available: true, last_error: 'x', sign_in_lost: true })).toEqual({ label: 'Sign-in lost', color: 'red' })
  })

  it('names a removed integration over the failed sync it causes', () => {
    expect(connectionStatus({ available: false, last_error: 'Not added', sign_in_lost: false })).toEqual({ label: 'Integration removed', color: 'grey' })
  })
})

describe('runs', () => {
  it('maps every status to a label and a chip colour', () => {
    expect(runStatusChip('succeeded')).toEqual({ label: 'Succeeded', color: 'green' })
    expect(runStatusChip('no_changes')).toEqual({ label: 'No changes', color: 'grey' })
    expect(runStatusChip('failed')).toEqual({ label: 'Failed', color: 'red' })
    expect(runStatusChip('running')).toEqual({ label: 'Running', color: 'blue' })
  })

  it('labels the kinds without the raw value', () => {
    expect(RUN_KIND_LABELS).toEqual({ sync: 'Sync', deliver: 'Delivery' })
  })

  it('sums up a sync, with skipped files only when there are some', () => {
    expect(syncRunSummary({ items_changed: 3, items_seen: 10, skipped: [] })).toBe('3 changed of 10')
    expect(syncRunSummary({
      items_changed: 3, items_seen: 10,
      skipped: [{ path: 'a.bin', reason: 'Unsupported format' }, { path: 'b.bin', reason: 'Too large' }],
    })).toBe('3 changed of 10 · 2 skipped')
  })

  it('cuts a version to 12 characters', () => {
    expect(shortVersion('0123456789abcdef0123')).toBe('0123456789ab')
    expect(shortVersion('abc')).toBe('abc')
  })
})
