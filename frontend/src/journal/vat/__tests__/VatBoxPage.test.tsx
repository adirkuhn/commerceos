// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectHoverCard } from '../../../test/hoverCard'
import { VAT_BOXES, type VatBoxes, type VatBoxLine, type VatBoxLinesPage, type VatReturn } from '../types'

vi.mock('../../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ default_currency: 'EUR' })) }))
vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../api', () => ({ getEntry: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../../invoices/api', () => ({ getInvoice: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../../lookups/useLookupAvailability', () => ({ useLookupAvailability: () => ({ vies: false, kvk: false }) }))
vi.mock('../api', () => ({ getVatReturn: vi.fn(), listBoxLines: vi.fn() }))
import * as api from '../api'
import { VatView } from '../VatView'

const ID = '11111111-1111-4111-8111-111111111111'
const PATH = `${ID}/boxes/1a`
const navigate = vi.fn()

const boxes = (turnover: number): VatBoxes => ({
  boxes: VAT_BOXES.map(box => ({ box, turnover: box === '1a' ? turnover : 0, vat: 0 })), owed: 0, reclaim: 0, payable: 0,
})
const ret: VatReturn = {
  period: { id: ID, start_date: '2026-01-01', end_date: '2026-03-31' }, status: 'filed', boxes: boxes(1000), now: boxes(1000),
  filed_elsewhere: false, changed_since_filed: true, can_file: false, corrections: [],
  correction: { boxes: boxes(77), entries: 1, needs_suppletie: false },
}
const line = (over: Partial<VatBoxLine> = {}): VatBoxLine => ({
  entry_id: 'e1', entry_date: '2026-02-01', description: '2026-0001', source_type: 'sales_invoice', source_id: 'inv-1',
  account_code: '8000', account_name: 'Sales', vat_code_name: '21% VAT', side: 'base', amount_minor: -100000, ...over,
})
const linesPage = (data: VatBoxLine[], total = data.length, cancelled = 0): VatBoxLinesPage => ({ data, meta: { total, cancelled, page: 1, per_page: 50 } })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getVatReturn).mockResolvedValue(ret)
  vi.mocked(api.listBoxLines).mockResolvedValue(linesPage([line()]))
})

const show = (query = '') =>
  renderAt(<VatView token="t" canPost isOwner path={PATH} navigate={navigate} />, '/bookkeeping/vat', `/bookkeeping/vat/${PATH}${query}`)

const asked = (over = {}) => ['t', ID, '1a', { correction: false, include_cancelled: false, page: 1, per_page: 50, ...over }]

describe('the records of a VAT box', () => {
  it('lists the records, linked to their documents, under the box and its amounts', async () => {
    show()
    await expectHoverCard(await screen.findByRole('button', { name: '2026-0001' }), '/invoices/inv-1')
    expect(api.listBoxLines).toHaveBeenCalledWith(...asked())
    expect(screen.getByRole('heading', { name: /1a Sales taxed at the standard rate/ })).toBeInTheDocument()
    expect(await screen.findByText(/1[.,]000[.,]00/, { selector: 'dd *' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: /VAT return$/ })).toHaveAttribute('href', `/bookkeeping/vat/${ID}`)
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: '2026-0001' }))
    expect(navigate).toHaveBeenCalledWith('/invoices/inv-1')
  })

  it('links a record booked by hand to its entry', async () => {
    vi.mocked(api.listBoxLines).mockResolvedValue(linesPage([line({ entry_id: 'e5', description: 'Correction', source_type: '', source_id: '' })]))
    show()
    await expectHoverCard(await screen.findByRole('button', { name: 'Correction' }), '/bookkeeping/entries/e5')
  })

  it('shows cancelled records on request, back on the first page', async () => {
    vi.mocked(api.listBoxLines).mockResolvedValue(linesPage([line()], 60, 4))
    const { router } = show('?page=2')
    await userEvent.click(await screen.findByRole('checkbox', { name: 'Show 4 cancelled records' }))
    await waitFor(() => expect(api.listBoxLines).toHaveBeenLastCalledWith(...asked({ include_cancelled: true })))
    expect(router.state.location.search).toBe('?cancelled=true')
  })

  it('keeps the page in the URL', async () => {
    vi.mocked(api.listBoxLines).mockResolvedValue(linesPage([line()], 120))
    const { router } = show()
    await userEvent.click(await screen.findByRole('button', { name: /next page/i }))
    await waitFor(() => expect(api.listBoxLines).toHaveBeenLastCalledWith(...asked({ page: 2 })))
    expect(router.state.location.search).toBe('?page=2')
  })

  it('shows the records and amounts of the pending correction', async () => {
    show('?correction=true')
    expect(await screen.findByText(/77[.,]00/)).toBeInTheDocument()
    expect(api.listBoxLines).toHaveBeenCalledWith(...asked({ correction: true }))
  })

  it('says when nothing is left, and when loading fails', async () => {
    vi.mocked(api.listBoxLines).mockResolvedValue(linesPage([], 0, 2))
    const first = show()
    expect(await screen.findByText('All records in this box cancel each other out.')).toBeInTheDocument()
    first.unmount()
    vi.mocked(api.listBoxLines).mockRejectedValue(new Error('x'))
    show()
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
