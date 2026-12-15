// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectHoverCard } from '../../../test/hoverCard'
import type { IcpListing, Oss, VatBoxes, VatReturn, VatReturnSummary } from '../types'
import { VAT_BOXES } from '../types'

vi.mock('../../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ default_currency: 'EUR' })) }))
vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../api', () => ({ getEntry: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../../invoices/api', () => ({ getInvoice: vi.fn(() => new Promise(() => {})) }))
vi.mock('../api', () => ({
  listVatReturns: vi.fn(), getVatReturn: vi.fn(), fileVatReturn: vi.fn(), fileVatCorrection: vi.fn(), listBoxLines: vi.fn(),
  fileVatReturnsElsewhere: vi.fn(),
  getIcp: vi.fn(), getOss: vi.fn(), setOssRegistration: vi.fn(), setOssRate: vi.fn(), fileOssReturn: vi.fn(),
  exportVatReturn: vi.fn(), exportIcp: vi.fn(), exportOss: vi.fn(),
}))
import * as api from '../api'
import { VatView } from '../VatView'

const lookups = vi.hoisted(() => ({ vies: false, kvk: false, token: 't' }))
vi.mock('../../../lookups/useLookupAvailability', () => ({ useLookupAvailability: () => lookups }))

const ID = '11111111-1111-4111-8111-111111111111'

function boxes(payable = 167): VatBoxes {
  return { boxes: VAT_BOXES.map(box => ({ box, turnover: box === '1a' ? 1000 : 0, vat: box === '1a' ? 210 : box === '5b' ? 43 : 0 })),
    owed: 210, reclaim: 43, payable }
}

const period = { id: ID, start_date: '2026-01-01', end_date: '2026-03-31' }

function summary(over: Partial<VatReturnSummary> = {}): VatReturnSummary {
  return { period, status: 'due', boxes: boxes(), filed_elsewhere: false, changed_since_filed: false, ...over }
}

function ret(over: Partial<VatReturn> = {}): VatReturn {
  return { ...summary(), now: boxes(), can_file: true, corrections: [], ...over }
}

const icp: IcpListing = { period, lines: [
  { country: 'DE', vat_number: 'DE123456789', goods: 500, services: 0, vat_check: { valid: true, checked_at: '2026-03-01T10:00:00Z' } },
  { country: 'BE', vat_number: 'BE0123456789', goods: 20, services: 0, vat_check: null },
],
  missing: [{ entry_id: 'e2', description: '2026-0002', amount_minor: 100 }] }

function oss(over: Partial<Oss> = {}): Oss {
  return {
    home: 'NL', registered: false, active: false, threshold_minor: 1_000_000,
    this_year: { year: 2026, sales_minor: 850_000, status: 'near' }, last_year: { year: 2025, sales_minor: 0, status: 'below' },
    rates: [{ id: 'r1', country: 'DE', name: 'DE 19%', tier: 'standard', rate_basis_points: 1900 }],
    quarters: [{ start_date: '2026-01-01', end_date: '2026-03-31', over: true, lines: [{ country: 'DE', rate_basis_points: 1900, base_minor: 10000, vat_minor: 1900 }], vat_minor: 1900 }],
    ...over,
  }
}

const navigate = vi.fn()

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listVatReturns).mockResolvedValue([summary(),
    summary({ period: { id: '44444444-4444-4444-8444-444444444444', start_date: '2025-10-01', end_date: '2025-12-31' }, status: 'filed',
      filed_at: '2026-01-20T10:00:00Z', changed_since_filed: true })])
  vi.mocked(api.getVatReturn).mockResolvedValue(ret())
  vi.mocked(api.getIcp).mockResolvedValue(icp)
  vi.mocked(api.getOss).mockResolvedValue(oss())
  vi.mocked(api.exportVatReturn).mockResolvedValue()
  vi.mocked(api.exportIcp).mockResolvedValue()
  vi.mocked(api.exportOss).mockResolvedValue()
  vi.mocked(api.listBoxLines).mockResolvedValue([{ entry_id: 'e1', entry_date: '2026-02-01', description: '2026-0001', source_type: 'sales_invoice',
    source_id: 'inv-1', account_code: '8000', account_name: 'Sales', vat_code_name: '21% VAT', side: 'base', amount_minor: -100000 }])
})

function show(path: string, canPost = true, isOwner = true) {
  renderAt(<VatView token="t" canPost={canPost} isOwner={isOwner} path={path} navigate={navigate} />, '/bookkeeping/vat')
}

const Q3 = { id: '33333333-3333-4333-8333-333333333333', start_date: '2025-07-01', end_date: '2025-09-30' }
const Q4 = { id: '44444444-4444-4444-8444-444444444444', start_date: '2025-10-01', end_date: '2025-12-31' }
const Q2 = { id: '22222222-2222-4222-8222-222222222222', start_date: '2026-04-01', end_date: '2026-06-30' }

describe('VAT returns filed before CommerceOS', () => {
  beforeEach(() => {
    vi.mocked(api.listVatReturns).mockResolvedValue([
      summary({ period: Q2, status: 'open' }), summary(), summary({ period: Q4 }), summary({ period: Q3 }),
    ])
  })

  it('lets the owner mark every return through the chosen one as filed elsewhere', async () => {
    const marked = (p: typeof period) => summary({ period: p, status: 'filed', filed_elsewhere: true, filed_at: '2026-07-01T10:00:00Z' })
    vi.mocked(api.fileVatReturnsElsewhere).mockResolvedValue([summary({ period: Q2, status: 'open' }), summary(), marked(Q4), marked(Q3)])
    show('')
    await userEvent.click(await screen.findByRole('button', { name: 'Filed before CommerceOS…' }))
    const dialog = await screen.findByRole('dialog')
    const pick = within(dialog).getByLabelText('Last return you filed elsewhere')
    expect(pick).toHaveValue(ID)
    expect(within(dialog).getAllByRole('option').map(o => o.getAttribute('value'))).toEqual([ID, Q4.id, Q3.id])
    expect(within(dialog).getByText(/3 periods will be marked/)).toBeInTheDocument()
    expect(within(dialog).getByText(/It can’t be undone/)).toBeInTheDocument()

    await userEvent.selectOptions(pick, Q4.id)
    expect(within(dialog).getByText(/2 periods will be marked/)).toBeInTheDocument()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Mark as filed elsewhere' }))
    await waitFor(() => expect(api.fileVatReturnsElsewhere).toHaveBeenCalledWith('t', Q4.id))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(screen.getAllByText('Filed elsewhere')).toHaveLength(2)
    expect(screen.getAllByText('Filed elsewhere, nothing to pay here')).toHaveLength(2)
  })

  it('shows the error when marking fails', async () => {
    vi.mocked(api.fileVatReturnsElsewhere).mockRejectedValue(new Error('boom'))
    show('')
    await userEvent.click(await screen.findByRole('button', { name: 'Filed before CommerceOS…' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Mark as filed elsewhere' }))
    expect(await within(dialog).findByRole('alert')).toBeInTheDocument()
  })

  it('is for the owner only, and only while a return is due', async () => {
    show('', true, false)
    await screen.findAllByText('To file')
    expect(screen.queryByRole('button', { name: 'Filed before CommerceOS…' })).not.toBeInTheDocument()
  })

  it('hides the action when nothing is due', async () => {
    vi.mocked(api.listVatReturns).mockResolvedValue([summary({ period: Q2, status: 'open' })])
    show('')
    await screen.findByText('Open')
    expect(screen.queryByRole('button', { name: 'Filed before CommerceOS…' })).not.toBeInTheDocument()
  })

  it('shows a return filed elsewhere without an amount to pay', async () => {
    vi.mocked(api.getVatReturn).mockResolvedValue(ret({ status: 'filed', filed_elsewhere: true, can_file: false, filed_at: '2026-07-01T10:00:00Z' }))
    show(ID)
    expect(await screen.findByText('Filed elsewhere')).toBeInTheDocument()
    expect(screen.getByText(/Filed outside CommerceOS/)).toBeInTheDocument()
    expect(screen.queryByText('Total to pay / to reclaim')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Mark as filed' })).not.toBeInTheDocument()
  })
})

describe('VatView', () => {
  it('lists the returns with their status and flags a filed one changed since', async () => {
    show('')
    expect(await screen.findByText('To file')).toBeInTheDocument()
    const rows = screen.getAllByRole('row')
    expect(within(rows[2]).getByText('Changed since filing')).toBeInTheDocument()
    expect(within(rows[1]).queryByText('Changed since filing')).not.toBeInTheDocument()
    await userEvent.click(screen.getAllByRole('row')[1])
    expect(navigate).toHaveBeenCalledWith(`/bookkeeping/vat/${ID}`)
  })

  it('shows the boxes, drills into a box and files the return', async () => {
    vi.mocked(api.fileVatReturn).mockResolvedValue(ret({ status: 'filed', can_file: false, filed_at: '2026-04-20T10:00:00Z' }))
    show(ID)
    expect(await screen.findByText('Sales taxed at the standard rate')).toBeInTheDocument()
    expect(screen.getByText('Total to pay / to reclaim')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /Sales taxed at the standard rate/ }))
    expect(api.listBoxLines).toHaveBeenCalledWith('t', ID, '1a', false)
    await expectHoverCard(await screen.findByRole('button', { name: '2026-0001' }), '/invoices/inv-1')
    await userEvent.click(screen.getByRole('button', { name: '2026-0001' }))
    expect(navigate).toHaveBeenCalledWith('/invoices/inv-1')

    await userEvent.click(screen.getByRole('button', { name: 'Mark as filed' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Mark as filed' }))
    await waitFor(() => expect(api.fileVatReturn).toHaveBeenCalledWith('t', ID))
    expect(await screen.findByText('Filed')).toBeInTheDocument()
  })

  it('says why a return cannot be filed yet and hides filing from readers', async () => {
    vi.mocked(api.getVatReturn).mockResolvedValue(ret({ status: 'open', can_file: false, blocked_code: 'VAT_PERIOD_NOT_OVER' }))
    show(ID)
    expect(await screen.findByText('A VAT return can be filed once its period has ended.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Mark as filed' })).toBeDisabled()
  })

  it('offers a pending correction for a filed period', async () => {
    vi.mocked(api.getVatReturn).mockResolvedValue(ret({ status: 'filed', can_file: false, filed_at: '2026-04-20T10:00:00Z',
      correction: { boxes: boxes(2100), entries: 2, needs_suppletie: true } }))
    vi.mocked(api.fileVatCorrection).mockResolvedValue(ret({ status: 'filed', can_file: false }))
    show(ID)
    expect(await screen.findByText(/2 bookings dated in later, open periods/)).toBeInTheDocument()
    expect(screen.getByText(/file a supplementary return/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Mark correction as filed' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Mark correction as filed' }))
    await waitFor(() => expect(api.fileVatCorrection).toHaveBeenCalledWith('t', ID))
  })

  it('flags EU customers not checked with VIES while checks are on', async () => {
    lookups.vies = true
    show(ID)
    const icpSection = await screen.findByRole('region', { name: 'EU sales listing (ICP)' })
    expect(await within(icpSection).findByText('Not checked with VIES')).toBeInTheDocument()
    lookups.vies = false
  })

  it('shows the card of a booking without a VAT number, and of a box line booked by hand', async () => {
    vi.mocked(api.listBoxLines).mockResolvedValue([{ entry_id: 'e5', entry_date: '2026-02-01', description: 'Correction', source_type: '',
      source_id: '', account_code: '8000', account_name: 'Sales', vat_code_name: '21% VAT', side: 'base', amount_minor: -100 }])
    show(ID)
    const icpSection = await screen.findByRole('region', { name: 'EU sales listing (ICP)' })
    await expectHoverCard(within(icpSection).getByRole('button', { name: '2026-0002' }), '/bookkeeping/entries/e2')
    await userEvent.click(screen.getByRole('button', { name: /Sales taxed at the standard rate/ }))
    await expectHoverCard(await screen.findByRole('button', { name: 'Correction' }), '/bookkeeping/entries/e5')
  })

  it('lists the EU sales and flags sales without a VAT number', async () => {
    show(ID)
    const icpSection = await screen.findByRole('region', { name: 'EU sales listing (ICP)' })
    expect(within(icpSection).getByText('DE123456789')).toBeInTheDocument()
    expect(within(icpSection).getByText('VIES: valid')).toBeInTheDocument()
    expect(within(icpSection).queryByText('Not checked with VIES')).not.toBeInTheDocument()
    expect(within(icpSection).getByRole('alert')).toHaveTextContent('no customer VAT number')
    await userEvent.click(within(icpSection).getByRole('button', { name: /CSV/ }))
    expect(api.exportIcp).toHaveBeenCalledWith('t', ID)
  })

  it('exports in the chosen file language', async () => {
    show(ID)
    await screen.findByText('Sales taxed at the standard rate')
    await userEvent.selectOptions(screen.getByLabelText('File language'), 'en')
    await userEvent.click(screen.getAllByRole('button', { name: /PDF/ })[0])
    expect(api.exportVatReturn).toHaveBeenCalledWith('t', ID, 'pdf', 'en')
  })
})

describe('OssView', () => {
  it('shows the threshold and the registration, and files a quarter', async () => {
    vi.mocked(api.fileOssReturn).mockResolvedValue(oss().quarters[0])
    show('oss')
    expect(await screen.findByText(/Nearing the €10,000 threshold/)).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('charged Dutch VAT')
    expect(screen.getByText('Not registered for the one-stop shop (OSS).')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Change in Bookkeeping settings.' })).toHaveAttribute('href', '/settings/bookkeeping')

    const quarters = screen.getByRole('region', { name: 'Quarterly OSS returns' })
    await userEvent.click(within(quarters).getByRole('button', { name: 'Mark as filed' }))
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Mark as filed' }))
    await waitFor(() => expect(api.fileOssReturn).toHaveBeenCalledWith('t', '2026-01-01'))
  })

  it('edits a country rate', async () => {
    vi.mocked(api.setOssRate).mockResolvedValue({ id: 'r1', country: 'DE', name: 'DE 20%', tier: 'standard', rate_basis_points: 2000 })
    show('oss')
    const field = await screen.findByLabelText('Rate for DE 19%')
    await userEvent.clear(field)
    await userEvent.type(field, '20')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    expect(api.setOssRate).toHaveBeenCalledWith('t', 'r1', 2000)
  })

  it('reads only for readers', async () => {
    show('oss', false)
    expect(await screen.findByText('19%')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Mark as filed' })).not.toBeInTheDocument()
  })
})
