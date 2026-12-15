import { describe, expect, it } from 'vitest'
import { checkCuts, describeBands, describeWeightedBands, nextCut, parseWeight, rangesOf, sameSetup, weightLabel } from './analysis-bands'

describe('analysis bands', () => {
  it('each band runs from its start to one below the band above, the first to 99', () => {
    expect(rangesOf([95, 75, 50])).toEqual([{ min: 95, max: 99 }, { min: 75, max: 94 }, { min: 50, max: 74 }])
    expect(describeBands([85, 65])).toBe('85–99%, 65–84%')
  })

  it('takes the starts in any order and sorts them highest first', () => {
    expect(checkCuts([65, 95, 80])).toEqual({ cuts: [95, 80, 65] })
  })

  it('refuses no band, too many, a start outside 1–99 and two equal starts', () => {
    for (const bad of [[], [95, 90, 85, 80, 75, 70, 65], [100], [0], [12.5], [NaN], [80, 80]]) {
      expect(checkCuts(bad)).toHaveProperty('error')
    }
  })

  it('suggests a new band 10 below the lowest, and none when there is no room', () => {
    expect(nextCut([85, 65])).toBe(55)
    expect(nextCut([5])).toBe(1)
    expect(nextCut([1])).toBeNull()
    expect(nextCut([95, 85, 75, 65, 55, 45])).toBeNull()
  })
})

describe('analysis band weights', () => {
  const org = {
    repetitions: 10, tm_101: 0, tm_100: 5,
    fuzzy: [{ min: 95, weight_pct: 20 }, { min: 85, weight_pct: 40 }, { min: 70, weight_pct: 60 }],
    new: 100, qe: 30,
  }

  it('two setups are the same when their bands and weights are, whatever the key order', () => {
    const { qe, ...rest } = org
    expect(sameSetup(org, { qe, ...rest })).toBe(true)
    expect(sameSetup(org, { ...org, qe: 31 })).toBe(false)
    expect(sameSetup(org, { ...org, fuzzy: org.fuzzy.slice(1) })).toBe(false)
  })

  it('reads a weight as a whole percent from 0 to 100', () => {
    expect(parseWeight('0')).toBe(0)
    expect(parseWeight('100')).toBe(100)
    for (const bad of ['', ' ', '101', '-1', '12.5', 'x']) expect(parseWeight(bad)).toBeNull()
  })

  it('gives each band column its weight', () => {
    expect(['repetitions', 'tm_101', 'tm_100', 'new', 'fuzzy_95', 'fuzzy_70', 'fuzzy_50'].map(b => weightLabel(org, b)))
      .toEqual(['10%', '0%', '5%', '100%', '20%', '60%', undefined])
  })

  it('names the fuzzy bands with their weights', () => {
    expect(describeWeightedBands({ ...org, fuzzy: [{ min: 85, weight_pct: 50 }, { min: 65, weight_pct: 100 }] }))
      .toBe('85–99% at 50%, 65–84% at 100%, New at 100%')
  })
})
