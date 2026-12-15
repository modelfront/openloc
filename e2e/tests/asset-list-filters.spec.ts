// E2E: the Customer, Source and Target filters and the Regex name search on
// the TM and term base lists, the regex running in its Web Worker. Both lists
// are fetched whole and filtered in the browser, so this pins that the list
// endpoints return the fields the filters read (customer_id,
// source_language, target_languages; a term base's languages from its terms)
// and that the bar narrows the real rows.
//
// Every row here is named with one run prefix, and each test first narrows to
// that prefix, so other data on the stack never reaches an assertion. Filters
// are mostly set through the URL (they are deep-linkable by design), with one
// pick through the filter icon's menu.

import { test, expect, type Page } from '@playwright/test'
import { login } from './helpers'

// The pid keeps two workers that start in the same millisecond apart.
const TS = `${Date.now()}${process.pid}`
const PREFIX = `AssetFilters ${TS}`

async function created(res: Awaited<ReturnType<Page['request']['post']>>): Promise<number> {
  expect(res.ok(), await res.text()).toBe(true)
  return (await res.json()).data.id
}

test.describe('asset list filters', () => {
  // The tests share the one data set beforeAll makes.
  test.describe.configure({ mode: 'serial' })

  let customerId: number
  let tmLegalDe: number
  let tmLegalFr: number
  let tmMarketing: number
  let tbLegal: number
  let tbMarketing: number

  test.beforeAll(async ({ browser }) => {
    const page = await browser.newPage()
    await login(page)
    const post = (url: string, data: unknown) => page.request.post(url, { data })

    customerId = await created(await post('/api/customers', { name: `${PREFIX} Customer` }))
    tmLegalDe = await created(await post('/api/tms', { name: `${PREFIX} Legal EN-DE`, source_language: 'en', target_languages: ['de'], customer_id: customerId }))
    tmLegalFr = await created(await post('/api/tms', { name: `${PREFIX} Legal EN-FR`, source_language: 'en', target_languages: ['fr'] }))
    tmMarketing = await created(await post('/api/tms', { name: `${PREFIX} Marketing FR-EN`, source_language: 'fr', target_languages: ['en'] }))

    // A term base's targets are the languages its terms are in.
    tbLegal = await created(await post('/api/terminology', { name: `${PREFIX} TB Legal`, source_language: 'en' }))
    await created(await post(`/api/terminology/${tbLegal}/concepts`, {
      definition: '', domain: '',
      terms: [{ language: 'en', text: 'contract', status: 'approved' }, { language: 'de', text: 'Vertrag', status: 'approved' }],
    }))
    tbMarketing = await created(await post('/api/terminology', { name: `${PREFIX} TB Marketing`, source_language: 'fr' }))
    await created(await post(`/api/terminology/${tbMarketing}/concepts`, {
      definition: '', domain: '',
      terms: [{ language: 'fr', text: 'campagne', status: 'approved' }, { language: 'en', text: 'campaign', status: 'approved' }],
    }))
    await page.close()
  })

  test.afterAll(async ({ browser }) => {
    const page = await browser.newPage()
    await login(page)
    for (const id of [tmLegalDe, tmLegalFr, tmMarketing]) if (id) await page.request.delete(`/api/tms/${id}`)
    for (const id of [tbLegal, tbMarketing]) if (id) await page.request.delete(`/api/terminology/${id}`)
    if (customerId) await page.request.delete(`/api/customers/${customerId}`)
    await page.close()
  })

  const q = `q=${encodeURIComponent(PREFIX)}`

  test('TM list: Customer from the filter icon, then Source and Target from the URL', async ({ page }) => {
    await login(page)
    await page.goto(`/memories?${q}`)
    const rows = page.getByTestId(/^tm-row-/)
    await expect(rows).toHaveCount(3)

    await page.getByTestId('tm-filter-menu').click()
    await page.getByTestId('tm-filter-menu-option-customer').click()
    await page.getByRole('button', { name: `${PREFIX} Customer` }).click()
    await expect(page.getByTestId('tm-filter-customer')).toContainText(`${PREFIX} Customer`)
    await expect(rows).toHaveCount(1)
    await expect(page.getByTestId(`tm-row-${tmLegalDe}`)).toBeVisible()
    await expect(page).toHaveURL(new RegExp(`customer_id=${customerId}`))

    await page.goto(`/memories?${q}&target=fr`)
    await expect(page.getByTestId('tm-filter-target')).toContainText('FR')
    await expect(rows).toHaveCount(1)
    await expect(page.getByTestId(`tm-row-${tmLegalFr}`)).toBeVisible()

    await page.goto(`/memories?${q}&source=fr`)
    await expect(rows).toHaveCount(1)
    await expect(page.getByTestId(`tm-row-${tmMarketing}`)).toBeVisible()

    await page.goto(`/memories?${q}&source=en&target=de`)
    await expect(rows).toHaveCount(1)
    await page.getByTestId('tm-filter-clear').click()
    await expect(page.getByTestId('tm-filter-source')).toHaveCount(0)
    await expect(page.getByTestId(`tm-row-${tmMarketing}`)).toBeVisible()
  })

  test('TM list: the Regex option turns the search into a pattern', async ({ page }) => {
    await login(page)
    await page.goto(`/memories?q=${encodeURIComponent(`^${PREFIX} Legal`)}`)
    // As plain text, "^" is a character no name holds.
    await expect(page.getByText('No translation memories match the current filter.')).toBeVisible()

    // The Regex toggle sits inside the search box. From the keyboard, Tab
    // onto it shows the cheat sheet and Enter turns the option on.
    await page.getByTestId('tm-list-search').focus()
    await page.keyboard.press('Tab')
    await expect(page.getByTestId('tm-filter-regex')).toBeFocused()
    await expect(page.getByTestId('regex-help-card')).toContainText('Regex search')
    await page.keyboard.press('Enter')
    await expect(page.getByTestId('tm-filter-regex')).toHaveAttribute('aria-pressed', 'true')
    await expect(page.getByTestId('regex-help-card')).toBeVisible()
    await expect(page.getByTestId(/^tm-row-/)).toHaveCount(2)
    await expect(page.getByTestId(`tm-row-${tmLegalDe}`)).toBeVisible()
    await expect(page.getByTestId(`tm-row-${tmLegalFr}`)).toBeVisible()
    await expect(page).toHaveURL(/regex=1/)

    // With the mouse, a hover shows the card. The card opens once the pointer
    // rests on the toggle, checked on mouse moves, and Playwright's hover is
    // one move: a move made while Escape is still closing the card is ignored.
    await page.keyboard.press('Escape')
    await expect(page.getByTestId('regex-help-card')).toHaveCount(0)
    await page.getByTestId('tm-filter-regex').hover()
    await expect(page.getByTestId('regex-help-card')).toBeVisible()

    await page.getByTestId('tm-list-search').fill(`(${PREFIX}`)
    await expect(page.getByTestId('tm-filter-regex-error')).toHaveText('Invalid regular expression')
    await expect(page.getByTestId(/^tm-row-/)).toHaveCount(0)

    // About 2^n steps on an n-character name: the worker is stopped after a
    // second, and the page keeps working.
    await page.getByTestId('tm-list-search').fill('^(.|.)*#$')
    await expect(page.getByTestId('tm-filter-regex-error')).toHaveText('Pattern too slow')
    await expect(page.getByTestId(/^tm-row-/)).toHaveCount(0)
    await page.getByTestId('tm-list-search').fill(`^${PREFIX} Marketing`)
    await expect(page.getByTestId('tm-filter-regex-error')).toHaveCount(0)
    await expect(page.getByTestId(`tm-row-${tmMarketing}`)).toBeVisible()
  })

  test('term base list: Source and Target come from the terms', async ({ page }) => {
    await login(page)
    const rows = page.getByTestId(/^term-base-row-/)

    await page.goto(`/terminology?${q}&target=de`)
    await expect(page.getByTestId('term-base-filter-target')).toContainText('DE')
    await expect(rows).toHaveCount(1)
    await expect(page.getByTestId(`term-base-row-${tbLegal}`)).toBeVisible()

    await page.goto(`/terminology?${q}&source=fr`)
    await expect(rows).toHaveCount(1)
    await expect(page.getByTestId(`term-base-row-${tbMarketing}`)).toBeVisible()

    await page.goto(`/terminology?${q}`)
    await expect(rows).toHaveCount(2)
    await page.getByTestId('term-base-filter-menu').click()
    await expect(page.getByTestId('term-base-filter-menu-option-target')).toBeVisible()
    await expect(page.getByTestId('term-base-filter-menu-option-customer')).toHaveCount(0)
  })
})
