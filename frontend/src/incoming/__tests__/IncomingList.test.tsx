// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { incomingDoc } from './fixtures'

vi.mock('../api', () => ({
  listIncoming: vi.fn(), createIncoming: vi.fn(), uploadIncoming: vi.fn(), bulkIncoming: vi.fn(),
  listIncomingDocumentDuplicates: vi.fn(async () => []), mergeIncomingDocuments: vi.fn(), fetchIncomingThumbnail: vi.fn(async () => null),
}))
import * as api from '../api'
import { IncomingList } from '../IncomingList'

beforeEach(() => vi.clearAllMocks())

describe('IncomingList', () => {
  it('offers no upload or new document when the user may not make one (#210)', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([incomingDoc()])

    renderAt(<IncomingList token="t" onOpen={vi.fn()} canCreate={false} />, '/incoming')

    await screen.findByRole('button', { name: 'F-2026-17' })
    expect(screen.queryByRole('button', { name: 'Choose files' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New' })).not.toBeInTheDocument()
    expect(screen.queryByTestId('incoming-file-input')).not.toBeInTheDocument()
    fireEvent.drop(screen.getByTestId('incoming-drop'), { dataTransfer: { files: [new File(['x'], 'a.pdf', { type: 'application/pdf' })], types: ['Files'] } })
    expect(api.uploadIncoming).not.toHaveBeenCalled()
    expect(api.createIncoming).not.toHaveBeenCalled()
  })

  it('offers upload but not New when the user may make documents but not type them (#222)', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([incomingDoc()])

    renderAt(<IncomingList token="t" onOpen={vi.fn()} canCreate canNew={false} />, '/incoming')

    await screen.findByRole('button', { name: 'F-2026-17' })
    expect(screen.getByRole('button', { name: 'Choose files' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'New' })).not.toBeInTheDocument()
  })

  it('lists documents with supplier, amount, state and a duplicate mark', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([
      incomingDoc({ possible_duplicate: true }),
      incomingDoc({ id: 'doc-2', status: 'booked', reference: 'F-9', settlement: { paid_minor: 0, balance_minor: 2420, state: 'overdue' } }),
    ])
    const onOpen = vi.fn()
    renderAt(<IncomingList token="t" onOpen={onOpen} />, '/incoming')

    const row = (await screen.findByRole('button', { name: 'F-2026-17' })).closest('tr')!
    expect(within(row).getByText('Beispiel GmbH')).toBeInTheDocument()
    expect(within(row).getByText('€24.20')).toBeInTheDocument()
    expect(within(row).getByText('To fill in')).toBeInTheDocument()
    expect(within(row).getByLabelText('Possible duplicate')).toBeInTheDocument()
    const booked = screen.getByRole('button', { name: 'F-9' }).closest('tr')!
    expect(within(booked).getByText('Overdue')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'F-9' }))
    expect(onOpen).toHaveBeenCalledWith('doc-2')
  })

  it('filters by what is left to do', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([])
    renderAt(<IncomingList token="t" onOpen={vi.fn()} />, '/incoming')
    const group = await screen.findByRole('group', { name: 'Show' })

    await userEvent.click(within(group).getByRole('button', { name: 'To pay' }))
    await waitFor(() => expect(api.listIncoming).toHaveBeenLastCalledWith('t', { state: 'open', q: undefined }))
    await userEvent.click(within(group).getByRole('button', { name: 'General' }))
    await waitFor(() => expect(api.listIncoming).toHaveBeenLastCalledWith('t', { kind: 'general', q: undefined }))
    await userEvent.click(within(group).getByRole('button', { name: 'To fill in' }))
    await waitFor(() => expect(api.listIncoming).toHaveBeenLastCalledWith('t', { status: 'draft', q: undefined }))
  })

  it('makes a draft of the chosen kind for every dropped file', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([])
    vi.mocked(api.uploadIncoming).mockResolvedValueOnce({ doc: incomingDoc(), alreadyStored: false }).mockRejectedValueOnce(new Error('too big'))
    renderAt(<IncomingList token="t" onOpen={vi.fn()} />, '/incoming')
    await screen.findByText(/Nothing has come in yet/)
    await userEvent.selectOptions(screen.getByLabelText('Add as'), 'receipt')

    const a = new File(['%PDF'], 'a.pdf', { type: 'application/pdf' })
    const b = new File(['%PDF'], 'b.pdf', { type: 'application/pdf' })
    fireEvent.drop(screen.getByTestId('incoming-drop'), { dataTransfer: { files: [a, b], types: ['Files'] } })

    await waitFor(() => expect(api.uploadIncoming).toHaveBeenCalledTimes(2))
    expect(api.uploadIncoming).toHaveBeenCalledWith('t', 'receipt', a)
    expect(await screen.findByText('b.pdf was not added: too big')).toBeInTheDocument()
  })

  it('says so when a dropped file is stored already', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([])
    vi.mocked(api.uploadIncoming).mockResolvedValueOnce({ doc: incomingDoc(), alreadyStored: true })
    renderAt(<IncomingList token="t" onOpen={vi.fn()} />, '/incoming')
    await screen.findByText(/Nothing has come in yet/)

    const a = new File(['%PDF'], 'a.pdf', { type: 'application/pdf' })
    fireEvent.drop(screen.getByTestId('incoming-drop'), { dataTransfer: { files: [a], types: ['Files'] } })

    expect(await screen.findByText('a.pdf is stored already (the same file): not added again.')).toBeInTheDocument()
  })

  it('books or deletes the picked drafts together', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([incomingDoc(), incomingDoc({ id: 'doc-2', reference: 'F-9', status: 'booked' })])
    vi.mocked(api.bulkIncoming).mockResolvedValue([{ id: 'doc-1', ok: true }])
    renderAt(<IncomingList token="t" onOpen={vi.fn()} />, '/incoming')

    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select all documents' }))
    await userEvent.click(screen.getByRole('button', { name: 'Book' }))

    await waitFor(() => expect(api.bulkIncoming).toHaveBeenCalledWith('t', 'book', ['doc-1']))
    expect(await screen.findByText('1 done, 0 left as they were.')).toBeInTheDocument()
  })

  it('sends the picked booked documents with money still to pay to a payment batch', async () => {
    vi.mocked(api.listIncoming).mockResolvedValue([
      incomingDoc(),
      incomingDoc({ id: 'doc-2', reference: 'F-9', status: 'booked' }),
      incomingDoc({ id: 'doc-3', reference: 'F-10', status: 'booked', settlement: { paid_minor: 2420, balance_minor: 0 } }),
    ])
    const { router } = renderAt(<IncomingList token="t" onOpen={vi.fn()} />, '/incoming')

    await userEvent.click(await screen.findByRole('checkbox', { name: 'Select all documents' }))
    await userEvent.click(screen.getByRole('button', { name: 'Pay (1)' }))

    await waitFor(() => expect(router.state.location.pathname + router.state.location.search).toBe('/bank/payments?pay=doc-2'))
  })
})
