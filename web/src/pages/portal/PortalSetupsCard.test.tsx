import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import type { PortalOrgSetup } from '@/api'

const api = vi.hoisted(() => ({
  getTemplate: vi.fn(),
  getPretranslateWorkflow: vi.fn(),
}))
vi.mock('@/api', async (importOriginal) => ({ ...(await importOriginal<object>()), ...api }))

import { PortalSetupsCard } from './PortalSetupsCard'
import { portalSettingsSchema, type PortalSettingsForm } from './portal-settings-form'

const candidates: PortalOrgSetup[] = [
  { template_id: 7, label: '', is_default: false, template_name: 'Raw MT · DeepL', mt_router_id: 2, mt_router_name: 'DeepL router', kind: 'ai', automated: true, text: true, source_language: '', target_languages: [],
    labels: [{ name: 'Customer', value: 'Acme', system_key: 'customer' }, { name: 'Domain', value: 'Legal', system_key: 'domain' }, { name: 'Region', value: 'Europe' }] },
  { template_id: 8, label: '', is_default: false, template_name: 'Raw MT · Claude', mt_router_id: 3, mt_router_name: 'Claude router', kind: 'ai', automated: true, text: true, source_language: 'en', target_languages: ['de'] },
  { template_id: 9, label: '', is_default: false, template_name: 'Raw MT · From English', mt_router_id: 3, mt_router_name: 'Claude router', kind: 'ai', automated: true, text: true, source_language: 'en', target_languages: [] },
  { template_id: 10, label: '', is_default: false, template_name: 'Raw MT · Into French', mt_router_id: 3, mt_router_name: 'Claude router', kind: 'ai', automated: true, text: true, source_language: '', target_languages: ['fr', 'it', 'es', 'pt', 'nl'] },
  // A person reviews: no MT router of its own to show.
  { template_id: 11, label: '', is_default: false, template_name: 'Translate and review', kind: 'human', automated: false, text: false, source_language: 'en', target_languages: ['de'] },
  // Machine translation, then a person reviews.
  { template_id: 12, label: '', is_default: false, template_name: 'MT and review', mt_router_id: 2, mt_router_name: 'DeepL router', kind: 'human', automated: true, text: false, source_language: '', target_languages: [] },
]

/** Template 11's detail: a Translation step, then a Review step. */
const reviewedTemplate = {
  template: { id: 11, name: 'Translate and review', workflow_id: 4, workflow_name: 'Standard', mt_router_name: null, mt_on_upload: false },
  workflow_steps: [
    { id: 1, name: 'Translation', step_order: 0, role_required: 'linguist', step_type: 'human' },
    { id: 2, name: 'Review', step_order: 1, role_required: 'linguist', step_type: 'human' },
  ],
}

beforeEach(() => {
  Object.values(api).forEach(f => f.mockReset())
  api.getTemplate.mockImplementation(async (id: number) => id === 11 ? reviewedTemplate : { ...reviewedTemplate, template: { ...reviewedTemplate.template, id }, workflow_steps: [] })
  api.getPretranslateWorkflow.mockResolvedValue({ id: 99, name: 'Pre-translation', steps: [] })
})

function Harness({ initial, offered = candidates, published = [] }: { initial: PortalSettingsForm['org_setups']; offered?: PortalOrgSetup[]; published?: PortalOrgSetup[] }) {
  const { control, register, watch, setValue, formState: { errors } } = useForm<PortalSettingsForm>({
    resolver: zodResolver(portalSettingsSchema),
    defaultValues: { org_setups: initial },
  })
  return (
    <PortalSetupsCard ready={false} candidates={offered} published={published} control={control} register={register}
      watch={watch} setValue={setValue} errors={errors} />
  )
}

function renderCard(initial: PortalSettingsForm['org_setups'], offered = candidates, published: PortalOrgSetup[] = []) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter><Harness initial={initial} offered={offered} published={published} /></MemoryRouter>
    </QueryClientProvider>,
  )
}

const item = (i: number) => screen.getByTestId(`portal-org-setup-item-${i}`)
/** Opens setup i in its window and returns the window. */
async function openSetup(i: number) {
  await userEvent.click(item(i))
  return screen.findByRole('dialog', { name: 'Edit setup' })
}
async function rowAction(i: number, action: 'make-default' | 'remove') {
  await userEvent.click(screen.getByTestId(`portal-org-setup-${action}-${i}`))
}

describe('PortalSetupsCard', () => {
  it('says what to do first while there is no setup, and links the help page', () => {
    renderCard([])
    expect(screen.getByRole('region', { name: 'Setups' })).toHaveTextContent('Not set up yet')
    expect(screen.getByText('Add a setup to start translating.')).toBeInTheDocument()
    // One short line of help, and the help page for the rest.
    expect(screen.getByRole('region', { name: 'Setups' })).toHaveTextContent('What people pick when they translate in the portal.')
    expect(screen.getByRole('link', { name: /^How setups work/ })).toHaveAttribute('href', '/docs/guides/translation-portal#portal-setups')
    expect(screen.getByRole('link', { name: /^How setups work/ })).toHaveAttribute('target', '_blank')
  })

  it('sends the admin to the Templates page when no template can be a setup', () => {
    renderCard([], [])
    expect(screen.getByText('No template can be used for a setup yet. Create a template with a workflow on the Templates page.')).toBeInTheDocument()
    expect(screen.queryByText('Add a setup to start translating.')).toBeNull()
  })

  it('shows one row per setup: name, Default, template, who works on it and languages, with no form open', () => {
    renderCard([
      { template_id: '7', label: 'General', is_default: true },
      { template_id: '11', label: 'Reviewed', is_default: false },
    ])
    expect(item(0)).toHaveTextContent('General')
    expect(item(0)).toHaveTextContent('Default')
    expect(item(0)).toHaveTextContent('Raw MT · DeepL')
    expect(screen.getByTestId('portal-org-setup-languages-0')).toHaveTextContent('Any language')
    expect(item(1)).toHaveTextContent('Reviewed')
    expect(item(1)).not.toHaveTextContent('Default')
    expect(item(1)).toHaveTextContent('Translate and review')
    expect(screen.queryByTestId('portal-org-setup-label-0')).toBeNull()
    expect(screen.queryByRole('dialog')).toBeNull()
    // A table, each column named.
    expect(within(screen.getByRole('table')).getAllByRole('columnheader').map(h => h.textContent))
      .toEqual(['Name', 'Template', 'Translated by', 'Languages', 'Actions'])
  })

  it("shows a saved setup's engine logos in place of the AI chip, and the AI chip while none are known", () => {
    const saved: PortalOrgSetup = { ...candidates[0], label: 'General', is_default: true,
      engines: [{ provider: 'deepl', name: 'DeepL' }, { provider: 'claude', name: 'Claude MT' }] }
    const hybrid: PortalOrgSetup = { ...candidates[5], label: 'Checked', is_default: false, engines: [{ provider: 'deepl', name: 'DeepL' }] }
    renderCard([
      { template_id: '7', label: 'General', is_default: true },
      { template_id: '8', label: 'Other', is_default: false },
      { template_id: '12', label: 'Checked', is_default: false },
    ], candidates, [saved, hybrid])
    const who = screen.getByTestId('portal-org-setup-kind-0')
    expect(within(who).getAllByRole('img').map(i => i.getAttribute('aria-label'))).toEqual(['DeepL', 'Claude MT'])
    expect(who).not.toHaveTextContent('AI')
    // A person works on it too: the Human chip stays, after the logos.
    // (A logo shows its initial until its icon loads.)
    expect(screen.getByTestId('portal-org-setup-kind-2')).toHaveTextContent(/^D?Human$/)
    expect(within(screen.getByTestId('portal-org-setup-kind-2')).getByRole('img', { name: 'DeepL' })).toBeInTheDocument()
    // No engines on file: the AI chip, no logos.
    expect(screen.getByTestId('portal-org-setup-kind-1')).toHaveTextContent('AI')
    expect(within(item(1)).queryAllByRole('img')).toHaveLength(0)
  })

  it('opens a setup from the keyboard too: its name is a button', async () => {
    renderCard([{ template_id: '7', label: 'General', is_default: true }])
    screen.getByRole('button', { name: 'Edit General' }).focus()
    await userEvent.keyboard('{Enter}')
    expect(await screen.findByRole('dialog', { name: 'Edit setup' })).toBeInTheDocument()
  })

  it('opens a setup in a window from a click on its row, with no Edit button', async () => {
    renderCard([
      { template_id: '7', label: 'General', is_default: true },
      { template_id: '11', label: 'Reviewed', is_default: false },
    ])
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    const dialog = await openSetup(1)
    expect(within(dialog).getByTestId('portal-org-setup-label-1')).toHaveValue('Reviewed')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Done' }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it("shows the template's workflow in the window, read only, with a link to edit the template", async () => {
    renderCard([{ template_id: '11', label: 'Reviewed', is_default: true }])
    await openSetup(0)
    const workflow = await screen.findByTestId('portal-org-setup-workflow-0')
    expect(await within(workflow).findByText('Translation')).toBeInTheDocument()
    expect(within(workflow).getByText('Review')).toBeInTheDocument()
    expect(api.getTemplate).toHaveBeenCalledWith(11)
    expect(within(workflow).getByRole('radio', { name: /Raw MT\/AI/ })).toBeDisabled()
    const edit = screen.getByRole('link', { name: /^Edit template/ })
    expect(edit).toHaveAttribute('href', '/templates/11/workflow')
    expect(edit).toHaveAttribute('target', '_blank')
  })

  it('names an unnamed setup after the template picked, and its row shows the languages', async () => {
    renderCard([{ template_id: '', label: '', is_default: true }])
    await openSetup(0)
    await userEvent.click(screen.getByTestId('portal-org-setup-template-0'))
    await userEvent.click(await screen.findByRole('option', { name: /Raw MT · Claude/ }))
    expect(screen.getByTestId('portal-org-setup-label-0')).toHaveValue('Raw MT · Claude')
    expect(screen.getByTestId('portal-org-setup-languages-0')).toHaveTextContent(/en → de/i)
  })

  it('offers New template in the template picker, opening the form in a new tab', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    renderCard([{ template_id: '', label: '', is_default: true }])
    await openSetup(0)
    await userEvent.click(screen.getByTestId('portal-org-setup-template-0'))
    await userEvent.click(await screen.findByTestId('portal-org-setup-template-0-action-new-template'))
    expect(open).toHaveBeenCalledWith('/templates/new', '_blank')
    open.mockRestore()
  })

  it("shows each template's languages on its row, an empty side as any language", () => {
    renderCard(['7', '8', '9', '10'].map((id, i) => ({ template_id: id, label: `Setup ${id}`, is_default: i === 0 })))
    const line = (i: number) => screen.getByTestId(`portal-org-setup-languages-${i}`).textContent
    expect(line(0)).toBe('Any language')
    expect(line(1)).toBe('en → de')
    expect(line(2)).toBe('en → any language')
    // Four codes, then a +N chip for the rest, each code its own element.
    expect(line(3)).toMatch(/^Any language → fr, it, es, pt\+1/)
    expect(screen.getByTestId('portal-org-setup-languages-3').querySelectorAll('.font-mono')).toHaveLength(4)
  })

  // Which chips each kind gets is pinned in chip-presets.test.tsx; here, only that the row passes them on.
  it("passes a setup's kind to its row's chips and to the picker", async () => {
    renderCard([
      { template_id: '11', label: 'Reviewed', is_default: true },
      { template_id: '12', label: 'Checked', is_default: false },
    ])
    expect([...screen.getByTestId('portal-org-setup-kind-1').children].map(c => c.textContent)).toEqual(['AI', 'Human'])
    await openSetup(0)
    await userEvent.click(screen.getByTestId('portal-org-setup-template-0'))
    const option = await screen.findByRole('option', { name: /Translate and review/ })
    expect(option).toHaveTextContent('Human')
  })

  it("shows the setup's labels in its window, Customer and Domain first", async () => {
    renderCard([{ template_id: '7', label: 'General', is_default: true }, { template_id: '8', label: 'Other', is_default: false }])
    await openSetup(0)
    expect(screen.getByTestId('portal-org-setup-labels-0')).toHaveTextContent('Customer: Acme · Domain: Legal · Region: Europe')
    await userEvent.click(screen.getByRole('button', { name: 'Done' }))
    // A template with no labels shows no label line.
    await openSetup(1)
    expect(screen.queryByTestId('portal-org-setup-labels-1')).toBeNull()
  })

  it('keeps a name the admin wrote', async () => {
    renderCard([{ template_id: '', label: 'Legal', is_default: true }])
    await openSetup(0)
    await userEvent.click(screen.getByTestId('portal-org-setup-template-0'))
    await userEvent.click(await screen.findByRole('option', { name: /Raw MT · DeepL/ }))
    expect(screen.getByTestId('portal-org-setup-label-0')).toHaveValue('Legal')
  })

  it('does not offer a template another setup already uses', async () => {
    renderCard([
      { template_id: '7', label: 'General', is_default: true },
      { template_id: '', label: '', is_default: false },
    ])
    await openSetup(1)
    await userEvent.click(screen.getByTestId('portal-org-setup-template-1'))
    expect(await screen.findByRole('option', { name: /Raw MT · Claude/ })).toBeInTheDocument()
    expect(screen.queryByRole('option', { name: /Raw MT · DeepL/ })).not.toBeInTheDocument()
  })

  it('makes a setup the default from its row or its window, and moves the Default mark', async () => {
    renderCard([
      { template_id: '7', label: 'General', is_default: true },
      { template_id: '8', label: 'Other', is_default: false },
      { template_id: '9', label: 'Third', is_default: false },
    ])
    await rowAction(1, 'make-default')
    expect(item(1)).toHaveTextContent('Default')
    expect(item(0)).not.toHaveTextContent('Default')
    // The row action does not also open the setup.
    expect(screen.queryByRole('dialog', { name: 'Edit setup' })).toBeNull()

    // The window has the same Make default as the row, and says Default once it is.
    const dialog = await openSetup(2)
    await userEvent.click(within(dialog).getByRole('button', { name: 'Make default' }))
    expect(within(dialog).queryByRole('button', { name: 'Make default' })).toBeNull()
    expect(within(dialog).getByTestId('portal-org-setup-default-2')).toHaveTextContent('Default')
    expect(item(2)).toHaveTextContent('Default')
    expect(item(1)).not.toHaveTextContent('Default')
  })

  it('offers no Make default on the default setup', async () => {
    renderCard([{ template_id: '7', label: 'General', is_default: true }])
    expect(screen.getByTestId('portal-org-setup-remove-0')).toBeInTheDocument()
    expect(screen.getByTestId('portal-org-setup-is-default-0')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.queryByTestId('portal-org-setup-make-default-0')).toBeNull()
  })

  it('adds a setup and opens it in the window', async () => {
    renderCard([{ template_id: '7', label: 'General', is_default: true }])
    await userEvent.click(screen.getByTestId('portal-org-setup-add'))
    const dialog = await screen.findByRole('dialog', { name: 'New setup' })
    expect(within(dialog).getByTestId('portal-org-setup-label-1')).toHaveValue('')
    // Nothing to remove or make default yet: only Done.
    expect(within(dialog).queryByRole('button', { name: 'Remove' })).toBeNull()
    expect(within(dialog).queryByRole('button', { name: 'Make default' })).toBeNull()
    expect(within(dialog).getByRole('button', { name: 'Done' })).toBeInTheDocument()
    expect(item(1)).toHaveTextContent('New setup')
  })

  it('removes a setup from its row menu or its window, only after a yes', async () => {
    renderCard([
      { template_id: '7', label: 'General', is_default: true },
      { template_id: '8', label: 'Legal', is_default: false },
      { template_id: '9', label: 'Sales', is_default: false },
    ])
    await rowAction(2, 'remove')
    const confirm = screen.getByRole('alertdialog')
    expect(confirm).toHaveTextContent('Remove Sales?')
    await userEvent.click(within(confirm).getByRole('button', { name: 'Cancel' }))
    expect(item(2)).toHaveTextContent('Sales')
    await rowAction(2, 'remove')
    await userEvent.click(screen.getByTestId('portal-org-setup-remove-confirm'))
    expect(screen.queryByTestId('portal-org-setup-item-2')).toBeNull()

    await openSetup(1)
    // The window's Remove is named like the menu's.
    await userEvent.click(within(screen.getByRole('dialog', { name: 'Edit setup' })).getByRole('button', { name: 'Remove' }))
    expect(screen.getByRole('alertdialog')).toHaveTextContent('Remove Legal?')
    await userEvent.click(screen.getByTestId('portal-org-setup-remove-confirm'))
    expect(screen.queryByTestId('portal-org-setup-item-1')).toBeNull()
    expect(screen.queryByRole('dialog', { name: 'Edit setup' })).toBeNull()
    expect(item(0)).toHaveTextContent('General')
  })

  it('keeps a default when the default setup is removed', async () => {
    renderCard([
      { template_id: '7', label: 'General', is_default: true },
      { template_id: '8', label: 'Legal', is_default: false },
    ])
    await rowAction(0, 'remove')
    await userEvent.click(screen.getByTestId('portal-org-setup-remove-confirm'))
    expect(item(0)).toHaveTextContent('Legal')
    expect(item(0)).toHaveTextContent('Default')
  })

  it('marks a saved setup whose template no longer qualifies, with no workflow to show', async () => {
    const gone: PortalOrgSetup = { template_id: 40, label: 'Old', is_default: false, template_name: 'Retired template', kind: 'ai', automated: true, text: true, source_language: '', target_languages: [] }
    renderCard([{ template_id: '7', label: 'General', is_default: true }, { template_id: '40', label: 'Old', is_default: false }], candidates, [gone])
    expect(screen.getByTestId('portal-org-setup-unusable-1')).toHaveTextContent('No longer usable')
    expect(screen.queryByTestId('portal-org-setup-kind-1')).toBeNull()
    await openSetup(1)
    expect(screen.queryByTestId('portal-org-setup-workflow-1')).toBeNull()
  })
})
