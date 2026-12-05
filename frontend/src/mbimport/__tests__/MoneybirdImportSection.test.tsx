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
}))
import * as api from '../api'
import { MoneybirdImportSection } from '../MoneybirdImportSection'

const KINDS = ['ledger_accounts', 'tax_rates', 'sales_invoices', 'purchase_invoices', 'receipts', 'contacts',
  'financial_accounts', 'financial_mutations', 'assets'] as const

function job(over: Partial<MoneybirdImport> = {}): MoneybirdImport {
  return {
    id: 'job-1', administration_id: '100', administration_name: 'Example Shop B.V.', state: 'running', step: 2,
    steps: KINDS.map((kind, i) => ({ kind, total: i < 2 ? 4 : i === 2 ? 10 : 0, done: i < 2 ? 4 : i === 2 ? 5 : 0, failed: 0 })),
    failures: 0, last_error: '', next_run_at: '2026-12-05T10:00:00Z', created_at: '2026-12-05T09:00:00Z', finished_at: null,
    problems: [], problem_count: 0, ...over,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = 'customer_owner'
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
    await userEvent.click(find)

    await waitFor(() => expect(api.listAdministrations).toHaveBeenCalledWith('tok', 'secret-token'))
    expect(await screen.findByLabelText('Administration')).toHaveValue('100')
    await userEvent.click(screen.getByRole('button', { name: 'Start import' }))

    await waitFor(() => expect(api.startImport).toHaveBeenCalledWith('tok', 'secret-token', '100'))
    expect(await screen.findByRole('progressbar', { name: 'Import progress' })).toBeInTheDocument()
    expect(screen.queryByLabelText('Moneybird API token')).not.toBeInTheDocument()
  })

  it('shows each step and stops the import under way', async () => {
    vi.mocked(api.getImport).mockResolvedValue(job())
    vi.mocked(api.cancelImport).mockResolvedValue(job({ state: 'cancelled' }))
    renderAt(<MoneybirdImportSection />, '/settings/moneybird-import')

    const progress = await screen.findByRole('progressbar', { name: 'Import progress' })
    expect(progress).toHaveAttribute('aria-valuenow', '28')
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

  it('lists what could not come in, and goes on after a stop with the token again', async () => {
    vi.mocked(api.getImport).mockResolvedValue(job({
      state: 'failed', last_error: 'Moneybird did not accept the API token', problem_count: 1,
      problems: [{ step: 'tax_rates', source_id: '23', message: 'the shop has no VAT code with this rate; add one and resume', at: '2026-12-05T09:01:00Z' }],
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
})
