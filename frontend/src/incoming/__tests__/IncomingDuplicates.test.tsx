// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import incomingSpec from '../../../../backend/api/incoming/openapi.yaml?raw'
import { renderAt } from '../../test/renderAt'
import type { DuplicatePair } from '../../dedupe/types'
import type { IncomingDuplicateSummary } from '../types'

vi.mock('../api', () => ({ listIncomingDocumentDuplicates: vi.fn(), mergeIncomingDocuments: vi.fn(), markIncomingNotDuplicate: vi.fn(), fetchIncomingThumbnail: vi.fn() }))
import * as api from '../api'
import { IncomingDuplicates } from '../IncomingDuplicates'

function summary(over: Partial<IncomingDuplicateSummary>): IncomingDuplicateSummary {
  return {
    id: 'd', kind: 'purchase_invoice', status: 'booked', supplier_name: 'Beispiel GmbH', reference: 'F-1', document_date: '2026-11-02',
    currency: 'EUR', gross_minor: 1210, paid_minor: 0, payments: 0, files: ['f.pdf'], has_preview: true, sources: ['upload'],
    created_at: '2026-11-02T10:00:00Z', ...over,
  }
}

const pair: DuplicatePair<IncomingDuplicateSummary> = {
  keep: summary({ id: 'keep-1' }),
  drop: summary({ id: 'drop-1', reference: 'F-1b', paid_minor: 1210, payments: 1, sources: ['email'], has_preview: false }),
  reasons: ['same_file'],
  strong: true,
}
const other: DuplicatePair<IncomingDuplicateSummary> = {
  keep: summary({ id: 'x' }), drop: summary({ id: 'y' }), reasons: ['same_amount'], strong: false,
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.fetchIncomingThumbnail).mockResolvedValue(new Blob(['jpg'], { type: 'image/jpeg' }))
  globalThis.URL.createObjectURL = vi.fn(() => 'blob:thumb')
  globalThis.URL.revokeObjectURL = vi.fn()
})

describe('IncomingDuplicates', () => {
  it('shows the pairs side by side with a picture of each file, and merges after the confirm', async () => {
    vi.mocked(api.listIncomingDocumentDuplicates).mockResolvedValue([pair, other])
    vi.mocked(api.mergeIncomingDocuments).mockResolvedValue({} as never)
    const onMerged = vi.fn()
    renderAt(<IncomingDuplicates token="t" onMerged={onMerged} />, '/incoming')

    expect(await screen.findByText('Possible duplicates (2)')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show' }))
    const row = screen.getAllByTestId('duplicate-pair')[0]
    expect(within(row).getByText('same file')).toBeInTheDocument()
    expect(within(row).getByText('Paid').closest('tr')).toHaveTextContent('1 payment, €12.10')
    expect(within(row).getByText('Came in by').closest('tr')).toHaveTextContent('Email')
    expect(await within(row).findByAltText("The document's file")).toHaveAttribute('src', 'blob:thumb')
    expect(api.fetchIncomingThumbnail).toHaveBeenCalledWith('t', 'keep-1')
    expect(api.fetchIncomingThumbnail).not.toHaveBeenCalledWith('t', 'drop-1')

    await userEvent.click(within(row).getByRole('button', { name: 'Merge' }))
    expect(api.mergeIncomingDocuments).not.toHaveBeenCalled()
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Merge' }))
    await waitFor(() => expect(api.mergeIncomingDocuments).toHaveBeenCalledWith('t', 'keep-1', 'drop-1'))
    expect(onMerged).toHaveBeenCalledWith('keep-1', 'drop-1')
  })

  it('keeps both on Not a duplicate: the pair goes, nothing is merged', async () => {
    vi.mocked(api.listIncomingDocumentDuplicates).mockResolvedValueOnce([pair, other]).mockResolvedValueOnce([other])
    vi.mocked(api.markIncomingNotDuplicate).mockResolvedValue()
    const onMerged = vi.fn()
    const onNotDuplicate = vi.fn()
    renderAt(<IncomingDuplicates token="t" onMerged={onMerged} onNotDuplicate={onNotDuplicate} />, '/incoming')
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))

    await userEvent.click(within(screen.getAllByTestId('duplicate-pair')[0]).getByRole('button', { name: 'Not a duplicate' }))

    await waitFor(() => expect(api.markIncomingNotDuplicate).toHaveBeenCalledWith('t', 'keep-1', 'drop-1'))
    expect(await screen.findByText('Possible duplicates (1)')).toBeInTheDocument()
    expect(onNotDuplicate).toHaveBeenCalled()
    expect(api.mergeIncomingDocuments).not.toHaveBeenCalled()
    expect(onMerged).not.toHaveBeenCalled()
  })

  it('tells two documents of one number apart in the confirm by their side', async () => {
    const twins = { ...pair, drop: { ...pair.drop, reference: 'F-1' } }
    vi.mocked(api.listIncomingDocumentDuplicates).mockResolvedValue([twins])
    renderAt(<IncomingDuplicates token="t" onMerged={vi.fn()} />, '/incoming')
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))

    await userEvent.click(screen.getByRole('button', { name: 'Merge' }))

    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('F-1 (right) moves to F-1 (left)')
  })

  it('on a document, shows only its own pairs', async () => {
    vi.mocked(api.listIncomingDocumentDuplicates).mockResolvedValue([pair, other])
    renderAt(<IncomingDuplicates token="t" only="drop-1" onMerged={vi.fn()} />, '/incoming')
    expect(await screen.findByText('Possible duplicates (1)')).toBeInTheDocument()
  })

  it('the summary type has exactly the fields the spec requires', () => {
    const fields: Record<keyof IncomingDuplicateSummary, boolean> = {
      id: true, kind: true, status: true, supplier_id: false, supplier_name: true, reference: true, document_date: false, currency: true,
      gross_minor: true, paid_minor: true, payments: true, files: true, has_preview: true, sources: true, created_at: true,
    }
    const block = incomingSpec.replace(/\r\n/g, '\n').split('\n    DuplicateSummary:\n')[1] ?? ''
    const required = (/\n {6}required: \[([^\]]*)\]/.exec(`\n${block}`)?.[1] ?? '').split(',').map(s => s.trim()).sort()
    expect(Object.entries(fields).filter(([, r]) => r).map(([k]) => k).sort()).toEqual(required)
  })
})
