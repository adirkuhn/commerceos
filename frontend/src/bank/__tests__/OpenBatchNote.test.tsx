// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'

vi.mock('../api', () => ({ listPayables: vi.fn() }))
import * as api from '../api'
import { OpenBatchNote } from '../OpenBatchNote'
import type { Payee } from '../types'

function payee(over: Partial<Payee> = {}): Payee {
  return {
    document_id: 'doc-1', reference: 'INV-1', supplier_name: 'Beispiel GmbH', iban: 'NL20INGB0001234567', bic: '', open_minor: 6050,
    currency: 'EUR', due_date: null, in_open_batch: false, open_batch: null, problem: '', ...over,
  }
}

beforeEach(() => { vi.clearAllMocks() })

describe('OpenBatchNote', () => {
  it('says the invoice waits in a Revolut payment draft', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([payee({ in_open_batch: true,
      open_batch: { batch_id: 'b-1', method: 'revolut_draft', execution_date: '2026-12-15', sent: true } })])
    renderAt(<OpenBatchNote token="t" documentId="doc-1" />, '/incoming/doc-1')

    expect(await screen.findByRole('status')).toHaveTextContent(/In a Revolut payment draft for .+ Approve it in Revolut/)
    expect(screen.getByRole('link', { name: 'Supplier payments' })).toHaveAttribute('href', '/bank/payments')
    expect(api.listPayables).toHaveBeenCalledWith('t', ['doc-1'])
  })

  it('says nothing when no batch holds it', async () => {
    vi.mocked(api.listPayables).mockResolvedValue([payee()])
    renderAt(<OpenBatchNote token="t" documentId="doc-1" />, '/incoming/doc-1')
    await waitFor(() => expect(api.listPayables).toHaveBeenCalled())
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })
})
