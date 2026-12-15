import { describe, it, expect, vi, beforeEach } from 'vitest'
import { cleanup, render, screen, waitFor, fireEvent, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { TooltipProvider } from '@/components/ui/tooltip'
import { ApiError, type Connection, type Extension } from '@/api'

vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual,
    listLanguages: vi.fn(async () => [{ code: 'en', name: 'English' }, { code: 'de', name: 'German' }]),
    listTemplates: vi.fn(async () => [{ id: 4, name: 'Docs template' }]),
  }
})
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

import { ConnectionForm } from './ConnectionForm'

const CONNECTOR: Extension = {
  id: 'github', name: 'GitHub', version: '1.0.0', provider: 'ext:github', capabilities: ['cms_connector'],
  settings: [
    { key: 'token', label: 'Access token', secret: true },
    { key: 'base_url', label: 'Endpoint', default: 'https://api.github.com' },
  ],
  allowed_hosts: ['{settings.base_url}'],
  config: [
    { key: 'repo', label: 'Repository', type: 'string', required: true, help: 'Owner and name, like acme/docs.' },
    { key: 'paths', label: 'Source paths', type: 'text' },
    { key: 'mode', label: 'Delivery', type: 'select', required: true, default: 'pr', options: [{ value: 'pr', label: 'Pull request' }, { value: 'push', label: 'Push to branch' }] },
    { key: 'draft', label: 'Open as draft', type: 'bool' },
  ],
  tier: 'sideloaded', created_at: '', updated_at: '',
}

const SAVED: Connection = {
  id: 7, ext_id: 'github', name: 'Docs', has_token: true, key_last4: 'ab12', has_license_key: false, base_url: '',
  config: { repo: 'acme/docs', paths: 'docs/**', mode: 'pr', draft: 'false' },
  template_id: 4, source_language: 'en', target_languages: ['de'], sync_interval_minutes: 60,
  next_sync_at: null, last_sync_at: null, last_error: '', available: true, created_at: '', updated_at: '',
}

function setup(props: Partial<Parameters<typeof ConnectionForm>[0]> = {}) {
  const submit = vi.fn(async () => undefined)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <TooltipProvider>
          <ConnectionForm connector={CONNECTOR} readOnly={false} submit={submit} {...props} />
        </TooltipProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return { submit: (props.submit as typeof submit | undefined) ?? submit }
}

const type = (testId: string, value: string) => fireEvent.change(screen.getByTestId(testId), { target: { value } })

describe('ConnectionForm', () => {
  beforeEach(() => vi.clearAllMocks())

  it('renders one control per config field, of the field type', async () => {
    setup()
    expect(screen.getByTestId('connection-config-repo').tagName).toBe('INPUT')
    expect(screen.getByTestId('connection-config-paths').tagName).toBe('TEXTAREA')
    expect(screen.getByTestId('connection-config-mode').tagName).toBe('SELECT')
    expect(screen.getByTestId('connection-config-draft')).toHaveAttribute('type', 'checkbox')
    // A select with a default starts on it.
    expect(screen.getByTestId('connection-config-mode')).toHaveValue('pr')
    expect(screen.getByText('Owner and name, like acme/docs.')).toBeInTheDocument()
    // The connector has an endpoint setting, so the field is offered with its default as the hint.
    expect(screen.getByTestId('connection-base-url')).toHaveAttribute('placeholder', 'https://api.github.com')
    expect(screen.getByTestId('connection-sends-data-to')).toHaveTextContent('Sends data to: the address you set')
    await screen.findByRole('option', { name: 'Docs template' })
  })

  it('names the access card and the submit after what the connector syncs', () => {
    setup()
    expect(screen.getByText('Access')).toBeInTheDocument()
    expect(screen.getByTestId('connection-submit')).toHaveTextContent('Add repo')
    cleanup()
    setup({ connector: { ...CONNECTOR, id: 'gitea' } })
    expect(screen.getByTestId('connection-submit')).toHaveTextContent('Add source')
    cleanup()
    setup({ saved: SAVED })
    expect(screen.getByTestId('connection-submit')).toHaveTextContent('Save changes')
  })

  it('has no license key field when the connector does not ask for one', () => {
    setup()
    expect(screen.queryByTestId('connection-license-key')).not.toBeInTheDocument()
  })

  it('shows a saved license key as saved, never its value', () => {
    setup({
      connector: { ...CONNECTOR, settings: [...CONNECTOR.settings, { key: 'license_key', label: 'GitHub license', secret: true }] },
      saved: { ...SAVED, has_license_key: true },
    })
    expect(screen.getByText('GitHub license')).toBeInTheDocument()
    expect(screen.getByTestId('connection-license-key')).toHaveAttribute('type', 'password')
    expect(screen.getByTestId('connection-license-key')).toHaveValue('')
    expect(screen.getByTestId('connection-license-key')).toHaveAttribute('placeholder', 'Saved — leave blank to keep it')
  })

  it('offers no endpoint field to a connector without the setting', () => {
    setup({ connector: { ...CONNECTOR, settings: [CONNECTOR.settings[0]] } })
    expect(screen.queryByTestId('connection-base-url')).not.toBeInTheDocument()
  })

  it('shows the required fields under themselves and sends nothing', async () => {
    const { submit } = setup()
    fireEvent.click(screen.getByTestId('connection-submit'))
    expect(await screen.findByText('Enter a name.')).toBeInTheDocument()
    expect(screen.getByText('Enter the access token.')).toBeInTheDocument()
    expect(screen.getByText('Enter the repository.')).toBeInTheDocument()
    expect(screen.getByText('Pick the template new projects are created from.')).toBeInTheDocument()
    expect(submit).not.toHaveBeenCalled()
  })

  it('creates with every value the form holds', async () => {
    const { submit } = setup()
    await screen.findByRole('option', { name: 'Docs template' })
    type('connection-name', 'Docs')
    type('connection-token', 'ghp_secret')
    type('connection-config-repo', 'acme/docs')
    fireEvent.click(screen.getByTestId('connection-config-draft'))
    type('connection-template', '4')
    const source = screen.getByRole('combobox', { name: 'Source language' })
    fireEvent.change(source, { target: { value: 'en' } })
    fireEvent.change(screen.getByLabelText('Add target languages...'), { target: { value: 'de' } })
    fireEvent.click(screen.getByTestId('connection-submit'))
    await waitFor(() => expect(submit).toHaveBeenCalledWith({
      ext_id: 'github', name: 'Docs', token: 'ghp_secret', base_url: '',
      config: { repo: 'acme/docs', paths: '', mode: 'pr', draft: 'true' },
      template_id: 4, source_language: 'en', target_languages: ['de'], sync_interval_minutes: 60,
    }))
  })

  it('on edit, keeps the saved token when the field is left empty', async () => {
    const { submit } = setup({ saved: SAVED })
    expect(screen.getByTestId('connection-token')).toHaveAttribute('placeholder', 'Saved — ends in ••••ab12')
    // Nothing changed yet: the save says so.
    expect(screen.getByTestId('connection-submit')).toHaveAttribute('aria-disabled', 'true')
    type('connection-name', 'Docs site')
    fireEvent.click(screen.getByTestId('connection-submit'))
    await waitFor(() => expect(submit).toHaveBeenCalledTimes(1))
    expect(submit).toHaveBeenCalledWith(expect.objectContaining({ name: 'Docs site', token: '', config: SAVED.config }))
  })

  it('shows a server field error under its field', async () => {
    const submit = vi.fn(async () => {
      throw new ApiError(400, 'GitHub did not accept this connection: Bad credentials', { error: { message: 'x', field: 'token' } })
    })
    setup({ saved: SAVED, submit })
    type('connection-token', 'wrong')
    fireEvent.click(screen.getByTestId('connection-submit'))
    expect(await screen.findByText('GitHub did not accept this connection: Bad credentials')).toBeInTheDocument()
    expect(screen.queryByTestId('connection-form-error')).not.toBeInTheDocument()
  })

  it('shows an error that names no field above the save', async () => {
    const submit = vi.fn(async () => { throw new ApiError(400, 'This integration is not added', { error: { message: 'x', field: 'ext_id' } }) })
    setup({ saved: SAVED, submit })
    type('connection-name', 'Renamed')
    fireEvent.click(screen.getByTestId('connection-submit'))
    expect(within(await screen.findByTestId('connection-form-error')).getByText('This integration is not added')).toBeInTheDocument()
  })

  it('is read-only for a project manager', () => {
    setup({ saved: SAVED, readOnly: true })
    expect(screen.queryByTestId('connection-submit')).not.toBeInTheDocument()
    expect(screen.getByTestId('connection-name')).toBeDisabled()
    expect(screen.getByTestId('connection-config-repo')).toBeDisabled()
    expect(screen.getByTestId('connection-config-draft')).toBeDisabled()
  })
})
