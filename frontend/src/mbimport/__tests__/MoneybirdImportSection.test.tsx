// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { CodedApiError } from '../../api/codedApiError'
import type { MoneybirdImport } from '../types'

const auth = vi.hoisted(() => ({ role: 'customer_owner' }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok', user: { role: auth.role } }) }))
vi.mock('../api', () => ({
  getImport: vi.fn(), listAdministrations: vi.fn(), startImport: vi.fn(), cancelImport: vi.fn(), resumeImport: vi.fn(),
  decideContact: vi.fn(), getSetup: vi.fn(), removeToken: vi.fn(),
}))
import * as api from '../api'
import { MoneybirdImportSection } from '../MoneybirdImportSection'

const KINDS = ['ledger_accounts', 'tax_rates', 'sales_invoices', 'external_sales_invoices', 'purchase_invoices', 'receipts', 'contacts',
  'financial_accounts', 'financial_mutations', 'assets', 'journal_documents', 'originals'] as const

function job(over: Partial<MoneybirdImport> = {}): MoneybirdImport {
  return {
    id: 'job-1', administration_id: '100', administration_name: 'Example Shop B.V.', state: 'running', step: 2,
    steps: KINDS.map((kind, i) => ({ kind, total: i < 2 ? 4 : i === 2 ? 10 : 0, done: i < 2 ? 4 : i === 2 ? 5 : 0, failed: 0 })),
    failures: 0, last_error: '', next_run_at: '2026-12-05T10:00:00Z', created_at: '2026-12-05T09:00:00Z', finished_at: null,
    problems: [], problem_count: 0, summary: { merged: 0, created: 0, to_review: 0 }, reviews: [], review_count: 0, ...over,
  }
}

const noSetup = { token_saved: false, token_set_at: null, chart_from_moneybird: false }

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
  vi.mocked(api.getSetup).mockResolvedValue(noSetup)
})

describe('MoneybirdImportSection', () => {
  it('finds the administrations for a token and starts the import', async () => {
    vi.mocked(api.getImport).mockResolvedValueOnce(null).mockResolvedValue(job({ state: 'queued', step: 0 }))
    vi.mocked(api.listAdministrations).mockResolvedValue([{ id: '100', name: 'Example Shop B.V.', country: 'NL', currency: 'EUR' }])
    vi.mocked(api.startImport).mockResolvedValue(job({ state: 'queued', step: 0 }))
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    const form = await screen.findByRole('form', { name: 'Start an import' })
    expect(screen.getByText(/not affiliated with Moneybird/)).toBeInTheDocument()
    const find = within(form).getByRole('button', { name: 'Find administrations' })
    expect(find).toBeDisabled()
    await userEvent.type(screen.getByLabelText('Moneybird API token'), 'secret-token')
    vi.mocked(api.getSetup).mockResolvedValue({ ...noSetup, token_saved: true, token_set_at: '2026-12-07T09:00:00Z' })
    await userEvent.click(find)

    await waitFor(() => expect(api.listAdministrations).toHaveBeenCalledWith('tok', 'secret-token'))
    expect(await screen.findByLabelText('Administration')).toHaveValue('100')
    expect(await screen.findByTestId('mb-token-saved')).toBeInTheDocument()
    expect(screen.getByLabelText(/New Moneybird API token/)).toHaveValue('')
    await userEvent.click(screen.getByRole('button', { name: 'Start import' }))

    await waitFor(() => expect(api.startImport).toHaveBeenCalledWith('tok', '', '100'))
    expect(await screen.findByRole('progressbar', { name: 'Import progress' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Moneybird API token')).not.toBeInTheDocument()
  })

  it('shows each step and stops the import under way', async () => {
    vi.mocked(api.getImport).mockResolvedValue(job())
    vi.mocked(api.cancelImport).mockResolvedValue(job({ state: 'cancelled' }))
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    const progress = await screen.findByRole('progressbar', { name: 'Import progress' })
    // Two steps and half the third of twelve.
    expect(progress).toHaveAttribute('aria-valuenow', '21')
    const steps = screen.getByRole('list', { name: 'Steps' })
    expect(within(steps).getByText('Sales invoices').parentElement).toHaveTextContent('5 of 10')
    expect(within(steps).getByText('Fixed assets').parentElement).toHaveTextContent('Waiting')
    expect(screen.queryByRole('form', { name: 'Start an import' })).not.toBeInTheDocument()

    vi.mocked(api.getImport).mockResolvedValue(job({ state: 'cancelled' }))
    await userEvent.click(screen.getByRole('button', { name: 'Stop import' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('What came in so far stays.')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Stop import' }))
    await waitFor(() => expect(api.cancelImport).toHaveBeenCalledWith('tok'))
  })

  it('shows what the import set up apart from problems', async () => {
    vi.mocked(api.getImport).mockResolvedValue(job({
      state: 'done', problem_count: 0,
      problems: [{ step: 'tax_rates', source_id: '217', message: 'created VAT code 6% "6% btw", sales', at: '2026-12-05T09:01:00Z', note: true }],
    }))
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    expect(await screen.findByText('1 thing set up for the shop')).toBeInTheDocument()
    expect(screen.getByText(/created VAT code 6%/)).toBeInTheDocument()
    expect(screen.queryByText(/needs? a look/)).not.toBeInTheDocument()
  })

  it('lists what could not come in, and goes on after a stop with the token again', async () => {
    vi.mocked(api.getImport).mockResolvedValue(job({
      state: 'failed', last_error: 'Moneybird did not accept the API token', problem_count: 1,
      problems: [{ step: 'tax_rates', source_id: '23', message: 'the shop has no VAT code with this rate; add one and resume', at: '2026-12-05T09:01:00Z', note: false }],
    }))
    vi.mocked(api.resumeImport).mockResolvedValue(job({ state: 'queued' }))
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    expect(await screen.findByText('Stopped')).toBeInTheDocument()
    expect(screen.getByText('Moneybird did not accept the API token')).toBeInTheDocument()
    expect(screen.getByText('1 record needs a look')).toBeInTheDocument()
    expect(screen.getByText(/#23/)).toBeInTheDocument()

    const resume = screen.getByRole('form', { name: 'Go on with the import' })
    await userEvent.type(within(resume).getByLabelText('Moneybird API token'), 'again')
    await userEvent.click(within(resume).getByRole('button', { name: 'Go on' }))
    await waitFor(() => expect(api.resumeImport).toHaveBeenCalledWith('tok', 'again'))
  })

  it('shows the reason when the token is refused', async () => {
    vi.mocked(api.getImport).mockResolvedValue(null)
    vi.mocked(api.listAdministrations).mockRejectedValue(new CodedApiError('MONEYBIRD_IMPORT_TOKEN_REJECTED', 'refused'))
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    await userEvent.type(await screen.findByLabelText('Moneybird API token'), 'bad')
    await userEvent.click(screen.getByRole('button', { name: 'Find administrations' }))
    expect(await screen.findByRole('alert')).toHaveTextContent("Moneybird didn't accept the API token.")
  })

  it('leaves starting an import to the owner', async () => {
    auth.role = 'customer_admin'
    vi.mocked(api.getImport).mockResolvedValue(null)
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    expect(await screen.findByText("Only the shop's owner can start an import from Moneybird.")).toBeInTheDocument()
    expect(screen.queryByRole('form', { name: 'Start an import' })).not.toBeInTheDocument()
  })

  it('shows the contact summary and lets the owner merge or add a held contact', async () => {
    const party = { name: '', email: '', phone: '', vat_number: '', kvk_number: '', street: '', postal_code: '', city: '', country: '' }
    const held = job({
      state: 'done', summary: { merged: 3, created: 5, to_review: 2 }, review_count: 2,
      reviews: [
        { kind: 'customer', source_id: '30', candidate_id: 'c-1', decision: null, created_at: '2026-12-07T10:00:00Z',
          contact: { ...party, name: 'Example Bakery B.V.', city: 'Amsterdam' }, candidate: { ...party, name: 'Example Bakery BV', city: 'Utrecht' } },
        { kind: 'supplier', source_id: '31', candidate_id: 's-1', decision: null, created_at: '2026-12-07T10:00:00Z',
          contact: { ...party, name: 'Beispiel GmbH' }, candidate: null },
      ],
    })
    vi.mocked(api.getImport).mockResolvedValue(held)
    vi.mocked(api.decideContact).mockResolvedValue({ ...held.reviews[0], decision: 'merge' })
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    expect(await screen.findByTestId('mb-summary')).toHaveTextContent('3 merged into records here, 5 added, 2 to review')
    expect(screen.getByRole('heading', { name: '2 contacts to check' })).toBeInTheDocument()
    const first = screen.getByRole('listitem', { name: 'Example Bakery B.V.' })
    expect(within(first).getByText('Utrecht')).toBeInTheDocument()
    expect(within(first).getByText('Customer here')).toBeInTheDocument()

    const second = screen.getByRole('listitem', { name: 'Beispiel GmbH' })
    expect(within(second).getByText('This record was deleted.')).toBeInTheDocument()
    expect(within(second).getByRole('button', { name: /^Merge into/ })).toBeDisabled()

    await userEvent.click(within(first).getByRole('button', { name: 'Merge into Example Bakery BV' }))
    await waitFor(() => expect(api.decideContact).toHaveBeenCalledWith('tok', 'customer', '30', 'merge'))
    await userEvent.click(within(second).getByRole('button', { name: 'Add as a new supplier' }))
    await waitFor(() => expect(api.decideContact).toHaveBeenCalledWith('tok', 'supplier', '31', 'create'))
    expect(screen.getByText(/run the import again/)).toBeInTheDocument()
  })

  it('staff see the contacts to check but cannot decide', async () => {
    auth.role = 'customer_admin'
    const party = { name: 'Example Bakery B.V.', email: '', phone: '', vat_number: '', kvk_number: '', street: '', postal_code: '', city: '', country: '' }
    vi.mocked(api.getImport).mockResolvedValue(job({ state: 'done', review_count: 1, summary: { merged: 0, created: 0, to_review: 1 },
      reviews: [{ kind: 'customer', source_id: '30', candidate_id: 'c-1', decision: null, created_at: '2026-12-07T10:00:00Z', contact: party, candidate: party }] }))
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')
    expect(await screen.findByRole('heading', { name: '1 contact to check' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /^Merge into/ })).not.toBeInTheDocument()
  })

  it('uses the saved token without asking for it, and removes it', async () => {
    vi.mocked(api.getImport).mockResolvedValue(null)
    vi.mocked(api.getSetup).mockResolvedValue({ token_saved: true, token_set_at: '2026-12-07T09:00:00Z', chart_from_moneybird: false })
    vi.mocked(api.listAdministrations).mockResolvedValue([{ id: '100', name: 'Example Shop B.V.', country: 'NL', currency: 'EUR' }])
    vi.mocked(api.removeToken).mockResolvedValue(noSetup)
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    const saved = await screen.findByTestId('mb-token-saved')
    expect(saved).toHaveTextContent('Moneybird token saved')
    expect(saved).not.toHaveTextContent('2026')
    const find = screen.getByRole('button', { name: 'Find administrations' })
    expect(find).toBeEnabled()
    await userEvent.click(find)
    await waitFor(() => expect(api.listAdministrations).toHaveBeenCalledWith('tok', ''))

    await userEvent.click(screen.getByRole('button', { name: 'Remove token' }))
    await waitFor(() => expect(api.removeToken).toHaveBeenCalledWith('tok'))
    expect(await screen.findByLabelText('Moneybird API token')).toBeInTheDocument()
    expect(screen.queryByTestId('mb-token-saved')).not.toBeInTheDocument()
  })

  it('says beforehand whether the chart comes from Moneybird', async () => {
    vi.mocked(api.getImport).mockResolvedValue(null)
    vi.mocked(api.getSetup).mockResolvedValue({ ...noSetup, chart_from_moneybird: true })
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')
    expect(await screen.findByTestId('mb-chart')).toHaveTextContent('set up from Moneybird')
  })

  it('links the categories to a chart already set up', async () => {
    vi.mocked(api.getImport).mockResolvedValue(null)
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')
    expect(await screen.findByTestId('mb-chart')).toHaveTextContent('linked to your chart of accounts')
  })

  it('says a queued import starts soon rather than showing a step as stuck', async () => {
    vi.mocked(api.getImport).mockResolvedValue(job({ state: 'queued', step: 0,
      steps: KINDS.map(kind => ({ kind, total: 0, done: 0, failed: 0 })) }))
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')
    expect(await screen.findByTestId('mb-starting')).toHaveTextContent('Starting within a minute')
    const steps = screen.getByRole('list', { name: 'Steps' })
    expect(within(steps).getByText('Categories').parentElement).toHaveTextContent('Waiting')
    expect(within(steps).getByText('Invoice PDFs')).toBeInTheDocument()
  })
})
