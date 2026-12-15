import { describe, it, expect } from 'vitest'
import { dimensionLabel, isLabelKey, metricLabel } from './metric-labels'

describe('history kind vs translation origin', () => {
  it('labels the two groupings differently', () => {
    expect(metricLabel('kind')).toBe('Change type')
    expect(metricLabel('origin')).toBe('Origin')
  })
})

describe('history measures', () => {
  it('are named for what they count', () => {
    expect(metricLabel('words_processed')).toBe('Post-editing volume')
    expect(metricLabel('segments_by_origin')).toBe('Translation activity by type')
    expect(metricLabel('source_volume')).toBe('Source volume')
    expect(metricLabel('editing_time')).toBe('Post-editing time')
    expect(metricLabel('post_edit_effort')).toBe('Post-editing effort')
  })
})

describe('performance measures', () => {
  it('read as plain words', () => {
    expect(metricLabel('tm_band')).toBe('TM match')
    expect(metricLabel('avg_hours')).toBe('Average hours')
    expect(metricLabel('words_per_hour')).toBe('Words per hour')
    expect(metricLabel('step_turnaround')).toBe('Step turnaround')
    expect(metricLabel('no_deadline')).toBe('No deadline')
  })
})

describe('dimensionLabel', () => {
  it("names a project label by the organization's name for it", () => {
    expect(dimensionLabel('label:12', { 'label:12': 'Domain' })).toBe('Domain')
  })

  it('falls back to a generic name for a label it cannot name', () => {
    expect(dimensionLabel('label:99', {})).toBe('Label')
  })

  it('names every other key as metricLabel does', () => {
    expect(dimensionLabel('target_language', { 'label:12': 'Domain' })).toBe('Target language')
  })

  it('recognizes only label:<digits>', () => {
    expect(isLabelKey('label:12')).toBe(true)
    for (const k of ['label:', 'label:x', 'customer', 'label:1;2']) expect(isLabelKey(k), k).toBe(false)
  })
})
