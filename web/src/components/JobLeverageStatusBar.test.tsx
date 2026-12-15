// The editor's bottom bar: the job's size first, then the live leverage
// bands. The target language lives in the breadcrumb, not here.

import { describe, it, expect, vi, afterEach } from 'vitest'
import { render, screen, cleanup } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import JobLeverageStatusBar from './JobLeverageStatusBar'

vi.mock('../api/analyses', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../api/analyses')>()
  const band = (words: number) => ({ segments: 1, words, words_needs_review: 0 })
  return {
    ...actual,
    getJobLeverage: vi.fn().mockResolvedValue({
      job_id: 7, target_language: 'de',
      // The project's own bands, highest first.
      tm_101: band(3), tm_100: band(6), fuzzy: [{ min: 92, max: 99, ...band(11) }, { min: 70, max: 91, ...band(15) }], new: band(110), repetitions: band(0),
    }),
  }
})

afterEach(cleanup)

function renderBar() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <JobLeverageStatusBar jobId={7} segmentCount={31} wordCount={145} />
    </QueryClientProvider>,
  )
}

describe('JobLeverageStatusBar', () => {
  it('opens with the job size, then the leverage bands, and no target language', async () => {
    renderBar()
    await screen.findByText('110 words')
    const bar = screen.getByTestId('job-leverage-bar')
    const text = bar.textContent ?? ''
    expect(text.indexOf('31 segments')).toBe(0)
    expect(text.indexOf('145 words')).toBeGreaterThan(0)
    expect(text.indexOf('145 words')).toBeLessThan(text.indexOf('Leverage:'))
    expect(text).not.toMatch(/→\s*de/)
  })

  it('ends with repetitions, after the 101% band', async () => {
    renderBar()
    await screen.findByText('110 words')
    const text = screen.getByTestId('job-leverage-bar').textContent ?? ''
    expect(text.indexOf('101%:')).toBeLessThan(text.indexOf('Repetitions:'))
    expect(text.indexOf('New:')).toBeLessThan(text.indexOf('101%:'))
  })

  it("shows the project's fuzzy bands by their ranges, lowest first, between New and 100%", async () => {
    renderBar()
    await screen.findByText('110 words')
    const text = screen.getByTestId('job-leverage-bar').textContent ?? ''
    const order = ['New: 110 words', '70–91%: 15 words', '92–99%: 11 words', '100%: 6 words', '101%: 3 words']
    for (const label of order) expect(text).toContain(label)
    for (let i = 1; i < order.length; i++) {
      expect(text.indexOf(order[i - 1])).toBeLessThan(text.indexOf(order[i]))
    }
  })
})
