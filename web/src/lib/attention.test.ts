import { describe, it, expect, vi, beforeEach, afterEach, type Mock } from 'vitest'
import { attentionHref, drawAttention } from './attention'

beforeEach(() => {
  vi.useFakeTimers()
  document.body.innerHTML = '<section id="card"><button id="pick">pick</button></section>'
})
afterEach(() => {
  vi.useRealTimers()
  document.body.innerHTML = ''
})

describe('drawAttention', () => {
  describe('with hold', () => {
    it('keeps the ring after its pulses, until the next click or key press anywhere', () => {
      const card = document.getElementById('card')!
      card.scrollIntoView = vi.fn()
      drawAttention({ target: card, hold: true })
      expect(card.dataset.attention).toBe('hold')
      vi.advanceTimersByTime(10 * 3 * 700)
      expect(card.dataset.attention).toBe('hold')
      window.dispatchEvent(new Event('pointerdown'))
      expect(card.dataset.attention).toBeUndefined()

      drawAttention({ target: card, hold: true })
      vi.advanceTimersByTime(0)
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab' }))
      expect(card.dataset.attention).toBeUndefined()
    })

    it('keeps the ring when called twice in a row on the same element (an effect run twice)', () => {
      const card = document.getElementById('card')!
      card.scrollIntoView = vi.fn()
      drawAttention({ target: card, hold: true })
      drawAttention({ target: card, hold: true })
      expect(card.dataset.attention).toBe('hold')
      vi.advanceTimersByTime(0)
      window.dispatchEvent(new Event('pointerdown'))
      expect(card.dataset.attention).toBeUndefined()
    })

    it('is not ended by the click that asked for it', () => {
      const card = document.getElementById('card')!
      card.scrollIntoView = vi.fn()
      // The call runs inside the click's own handling.
      window.addEventListener('pointerdown', () => drawAttention({ target: card, hold: true }), { once: true })
      window.dispatchEvent(new Event('pointerdown'))
      expect(card.dataset.attention).toBe('hold')
      vi.advanceTimersByTime(0)
      window.dispatchEvent(new Event('pointerdown'))
      expect(card.dataset.attention).toBeUndefined()
    })
  })

  describe('with follow', () => {
    let top: number
    let scroll: Mock<Element['scrollIntoView']>
    beforeEach(() => {
      document.body.innerHTML = '<aside><section><p id="reply">reply</p></section><p id="other">other</p></aside>'
      const reply = document.getElementById('reply')!
      // The target sits at `top` until the page scrolls to it, which puts it at 300.
      top = 900
      scroll = vi.fn<Element['scrollIntoView']>(() => { top = 300 })
      reply.scrollIntoView = scroll
      reply.getBoundingClientRect = () => ({ top }) as DOMRect
    })

    it('jumps to the target, and again each time content landing above moves it', () => {
      drawAttention({ target: '#reply', follow: true })
      expect(scroll).toHaveBeenCalledTimes(1)
      expect(scroll).toHaveBeenLastCalledWith({ behavior: 'instant', block: 'center' })

      // Nothing moved: no second jump.
      vi.advanceTimersToNextFrame()
      expect(scroll).toHaveBeenCalledTimes(1)
      // A section above filled in and pushed the target down.
      top = 480
      vi.advanceTimersToNextFrame()
      expect(scroll).toHaveBeenCalledTimes(2)
    })

    it('stops when the ring ends', () => {
      drawAttention({ target: '#reply', follow: true })
      vi.advanceTimersByTime(3 * 700)
      top = 480
      vi.advanceTimersToNextFrame()
      expect(scroll).toHaveBeenCalledTimes(1)
    })

    it('stops as soon as the user scrolls, so it never fights them', () => {
      drawAttention({ target: '#reply', follow: true })
      window.dispatchEvent(new Event('wheel'))
      top = 480
      vi.advanceTimersToNextFrame()
      expect(scroll).toHaveBeenCalledTimes(1)
    })

    it('a later call takes over from the one before it', () => {
      drawAttention({ target: '#reply', follow: true })
      drawAttention({ target: '#other', follow: true })
      top = 480
      vi.advanceTimersToNextFrame()
      expect(scroll).toHaveBeenCalledTimes(1)
    })
  })

  it('scrolls the target into view, focuses the control, and rings the target for a moment', () => {
    const card = document.getElementById('card')!
    const scroll = vi.spyOn(card, 'scrollIntoView')
    drawAttention({ target: '#card', focus: '#pick' })

    expect(scroll).toHaveBeenCalledWith({ behavior: 'smooth', block: 'center' })
    expect(document.activeElement).toBe(document.getElementById('pick'))
    expect(card.dataset.attention).toBe('')
    // The keyframes and the removal run on the same numbers.
    expect(card.style.getPropertyValue('--attention-pulses')).toBe('3')
    expect(card.style.getPropertyValue('--attention-pulse-ms')).toBe('700ms')

    vi.advanceTimersByTime(3 * 700 - 1)
    expect(card.dataset.attention).toBe('')
    vi.advanceTimersByTime(1)
    expect(card.dataset.attention).toBeUndefined()
  })

  it('with ring false, scrolls and focuses but leaves the target unmarked', () => {
    const card = document.getElementById('card')!
    const scroll = vi.spyOn(card, 'scrollIntoView')
    drawAttention({ target: '#card', focus: '#pick', ring: false })

    expect(scroll).toHaveBeenCalledWith({ behavior: 'smooth', block: 'center' })
    expect(document.activeElement).toBe(document.getElementById('pick'))
    expect(card.dataset.attention).toBeUndefined()
  })

  it('waits for a target that is still rendering', () => {
    document.body.innerHTML = ''
    drawAttention({ target: '#late' })
    document.body.innerHTML = '<div id="late"></div>'
    vi.advanceTimersToNextFrame()
    expect(document.getElementById('late')!.dataset.attention).toBe('')
  })

  it('stops waiting once its frame budget is spent', () => {
    document.body.innerHTML = ''
    drawAttention({ target: '#late', framesLeft: 2 })
    vi.advanceTimersToNextFrame()
    vi.advanceTimersToNextFrame()
    vi.advanceTimersToNextFrame()
    // A target that shows up after the budget is not ringed: the retry ended.
    document.body.innerHTML = '<div id="late"></div>'
    vi.advanceTimersToNextFrame()
    vi.advanceTimersToNextFrame()
    expect(document.getElementById('late')!.dataset.attention).toBeUndefined()
  })

  it('a second call restarts the ring, and the first call\'s timer does not cut it short', () => {
    const card = document.getElementById('card')!
    drawAttention({ target: '#card' })
    vi.advanceTimersByTime(1500)
    drawAttention({ target: '#card' })
    vi.advanceTimersByTime(1000)
    // 2500 ms after the first call: its timer would have fired at 2100.
    expect(card.dataset.attention).toBe('')
    vi.advanceTimersByTime(1100)
    expect(card.dataset.attention).toBeUndefined()
  })
})

describe('attentionHref', () => {
  it('adds the attention key to a path, keeping any query it already has', () => {
    expect(attentionHref('/ai', 'ai-router-12')).toBe('/ai?attention=ai-router-12')
    expect(attentionHref('/dashboards?tab=mine', 'chart-3')).toBe('/dashboards?tab=mine&attention=chart-3')
  })
})
