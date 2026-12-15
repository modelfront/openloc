import { describe, it, expect } from 'vitest'
import { count, countIs, matchCount, withArticle } from './plural'

describe('count', () => {
  it('puts the noun in the plural unless the count is 1', () => {
    expect(count(0, 'member')).toBe('0 members')
    expect(count(1, 'member')).toBe('1 member')
    expect(count(59, 'member')).toBe('59 members')
  })

  it('formats the number for the locale', () => {
    expect(count(1234, 'segment')).toBe('1,234 segments')
  })

  it('renders nothing for a missing count', () => {
    expect(count(null, 'member')).toBe('')
  })
})

describe('matchCount', () => {
  it('agrees the verb with the count', () => {
    expect(matchCount(1)).toBe('1 matches')
    expect(matchCount(0)).toBe('0 match')
    expect(matchCount(4)).toBe('4 match')
  })
})

describe('countIs', () => {
  it('agrees the noun and the verb with the count', () => {
    expect(countIs(1, 'task')).toBe('1 task is')
    expect(countIs(3, 'task')).toBe('3 tasks are')
    expect(countIs(2, 'selected task')).toBe('2 selected tasks are')
  })
})

describe('withArticle', () => {
  it('uses "an" before a vowel and "a" otherwise', () => {
    expect(withArticle('OpenAI')).toBe('an OpenAI')
    expect(withArticle('Claude')).toBe('a Claude')
    expect(withArticle('Microsoft Azure')).toBe('a Microsoft Azure')
  })
})
