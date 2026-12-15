// @vitest-environment jsdom
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'

vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../incoming/api', () => ({ getIncoming: vi.fn(), fetchIncomingThumbnail: vi.fn() }))

import * as incomingApi from '../../incoming/api'
import { EntityLink } from '../EntityLink'
import { forgetSummaries, loadPreview, loadSummary } from '../summaries'
import { invalidateEntity } from '../entityCache'
import type { IncomingDocument } from '../../incoming/types'

const bill = {
  id: 'in-1', kind: 'purchase_invoice', status: 'booked', supplier_name: 'Example Supplies B.V.', reference: 'INV-2026-0042',
  document_date: '2026-11-03', due_date: '2026-12-03', currency: 'EUR',
  totals: { net_minor: 10000, vat_minor: 2100, gross_minor: 12100, by_rate: [] },
  settlement: { paid_minor: 0, balance_minor: 12100, state: 'open' },
} as unknown as IncomingDocument

const jpeg = new Blob(['jpeg'], { type: 'image/jpeg' })

let created: number
let revoked: string[]

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
  created = 0
  revoked = []
  URL.createObjectURL = vi.fn(() => `blob:thumb-${++created}`)
  URL.revokeObjectURL = vi.fn((u: string) => { revoked.push(u) })
  vi.mocked(incomingApi.getIncoming).mockResolvedValue(bill)
  vi.mocked(incomingApi.fetchIncomingThumbnail).mockResolvedValue(jpeg)
})

afterEach(() => vi.useRealTimers())

describe('incoming document summary', () => {
  it('tells the supplier, number, dates, total, kind and payment state', async () => {
    const s = await loadSummary('t', 'incoming', 'in-1')

    expect(incomingApi.getIncoming).toHaveBeenCalledWith('t', 'in-1')
    expect(s.title).toBe('INV-2026-0042')
    expect(s.status).toBe('open')
    expect(s.facts).toEqual([
      { label: 'supplier', kind: 'text', value: 'Example Supplies B.V.' },
      { label: 'kind', kind: 'term', value: 'purchase_invoice' },
      { label: 'date', kind: 'date', value: '2026-11-03' },
      { label: 'due', kind: 'date', value: '2026-12-03' },
      { label: 'total', kind: 'money', minor: 12100, currency: 'EUR' },
    ])
  })

  it('calls a draft a draft', async () => {
    vi.mocked(incomingApi.getIncoming).mockResolvedValue({ ...bill, status: 'draft', reference: '', supplier_name: undefined } as IncomingDocument)

    const s = await loadSummary('t', 'incoming', 'in-1')

    expect(s.status).toBe('draft')
    expect(s.title).toBe('')
    expect(s.facts.map(f => f.label)).not.toContain('supplier')
  })

  it('says a credit note partly paid back is partly received', async () => {
    vi.mocked(incomingApi.getIncoming).mockResolvedValue({ ...bill, kind: 'credit_note', settlement: { paid_minor: -100, balance_minor: -12000, state: 'partly_paid' } } as IncomingDocument)

    const s = await loadSummary('t', 'incoming', 'in-1')

    expect(s.status).toBe('partially_received')
  })
})

describe('incoming document preview', () => {
  it('loads a thumbnail once while fresh, and again after the document changed', async () => {
    await loadPreview('t', 'incoming', 'in-1')
    await loadPreview('t', 'incoming', 'in-1')
    expect(incomingApi.fetchIncomingThumbnail).toHaveBeenCalledTimes(1)
    expect(incomingApi.fetchIncomingThumbnail).toHaveBeenCalledWith('t', 'in-1')

    invalidateEntity('incoming', 'in-1')
    await loadPreview('t', 'incoming', 'in-1')

    expect(incomingApi.fetchIncomingThumbnail).toHaveBeenCalledTimes(2)
  })

  it('has none for other records', async () => {
    expect(await loadPreview('t', 'customer', 'c-1')).toBeNull()
    expect(incomingApi.fetchIncomingThumbnail).not.toHaveBeenCalled()
  })
})

async function openCard() {
  act(() => screen.getByRole('link', { name: 'INV-2026-0042' }).focus())
  return screen.findByRole('dialog', { name: 'INV-2026-0042' }, { timeout: 2000 })
}

describe('incoming document hover card', () => {
  it('shows the facts without waiting for the picture, then the picture', async () => {
    let send: (b: Blob | null) => void = () => {}
    vi.mocked(incomingApi.fetchIncomingThumbnail).mockReturnValue(new Promise(res => { send = res }))
    renderAt(<EntityLink type="incoming" id="in-1">INV-2026-0042</EntityLink>, '/')

    const card = await openCard()

    expect(card).toHaveTextContent('Example Supplies B.V.')
    expect(card).toHaveTextContent('Purchase invoice')
    const box = within(card).getByTestId('entity-preview')
    expect(box).toHaveAttribute('aria-busy', 'true')
    expect(within(card).queryByRole('img')).toBeNull()

    await act(async () => { send(jpeg) })

    const img = within(card).getByRole('img', { name: 'Picture of the document' })
    expect(img).toHaveAttribute('src', 'blob:thumb-1')
    expect(box).toHaveAttribute('aria-busy', 'false')
    expect(within(card).getByRole('link', { name: 'Open incoming document' })).toHaveAttribute('href', '/incoming/in-1')
  })

  it('frees the picture’s address when the card closes', async () => {
    renderAt(<EntityLink type="incoming" id="in-1">INV-2026-0042</EntityLink>, '/')
    const card = await openCard()
    await within(card).findByRole('img')

    fireEvent.keyDown(document, { key: 'Escape' })

    await waitFor(() => expect(revoked).toEqual(['blob:thumb-1']))
  })

  it('leaves the picture out when the document has none', async () => {
    vi.mocked(incomingApi.fetchIncomingThumbnail).mockResolvedValue(null)
    renderAt(<EntityLink type="incoming" id="in-1">INV-2026-0042</EntityLink>, '/')

    const card = await openCard()

    await waitFor(() => expect(within(card).queryByTestId('entity-preview')).toBeNull())
    expect(card).toHaveTextContent('Example Supplies B.V.')
  })

  it('keeps the facts when the picture fails', async () => {
    vi.mocked(incomingApi.fetchIncomingThumbnail).mockRejectedValue(new Error('down'))
    renderAt(<EntityLink type="incoming" id="in-1">INV-2026-0042</EntityLink>, '/')

    const card = await openCard()

    await waitFor(() => expect(within(card).queryByTestId('entity-preview')).toBeNull())
    expect(card).toHaveTextContent('INV-2026-0042')
  })
})

describe('opening a document in a new tab', () => {
  // Whether the app prevented a click's default (the browser following the
  // link, in a new tab with a modifier). Read last, on window; it then
  // stops jsdom, which cannot open pages, from following it.
  let prevented: boolean[]
  const watch = (e: MouseEvent) => { prevented.push(e.defaultPrevented); e.preventDefault() }
  beforeEach(() => { prevented = []; window.addEventListener('click', watch) })
  afterEach(() => window.removeEventListener('click', watch))

  it('leaves shift-, ctrl-, cmd- and middle-clicks to the browser, with the card open or not', async () => {
    const { router } = renderAt(<EntityLink type="incoming" id="in-1">INV-2026-0042</EntityLink>, '/')
    const link = screen.getByRole('link', { name: 'INV-2026-0042' })
    expect(link).toHaveAttribute('href', '/incoming/in-1')

    for (const mod of [{ shiftKey: true }, { ctrlKey: true }, { metaKey: true }]) fireEvent.click(link, { button: 0, ...mod })
    fireEvent.pointerOver(link, { pointerType: 'mouse' })
    await screen.findByRole('dialog', {}, { timeout: 2000 })
    fireEvent.click(link, { button: 0, shiftKey: true })
    fireEvent.click(link, { button: 1 })

    expect(prevented).toEqual([false, false, false, false, false])
    expect(router.state.location.pathname).toBe('/')
  })

  it('opens the document in the app on a plain click', async () => {
    const { router } = renderAt(<EntityLink type="incoming" id="in-1">INV-2026-0042</EntityLink>, '', '/')

    fireEvent.click(screen.getByRole('link', { name: 'INV-2026-0042' }), { button: 0 })

    expect(prevented).toEqual([true])
    expect(router.state.location.pathname).toBe('/incoming/in-1')
  })
})
