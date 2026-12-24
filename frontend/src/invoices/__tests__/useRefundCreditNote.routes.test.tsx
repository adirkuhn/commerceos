// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'

vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
import { useRefundCreditNote } from '../useRefundCreditNote'

// #295: "Make credit note" on a refund is offered for the rules of
// salesOrders.makeRefundCreditNote; against the real client it calls only
// that action's route, then opens the draft credit note.
afterEach(() => { vi.unstubAllGlobals() })

let where = ''
function Where() { where = useLocation().pathname; return null }
const wrapper = ({ children }: { children: ReactNode }) => (
  <MemoryRouter initialEntries={['/sales-orders/so-1']}>
    <Routes><Route path="*" element={<>{children}<Where /></>} /></Routes>
  </MemoryRouter>
)

describe('useRefundCreditNote', () => {
  it('knows the order\'s invoice is issued, and makes a refund\'s credit note through the routes of salesOrders.makeRefundCreditNote', async () => {
    const writes = recordWrites(method => (method === 'GET'
      ? [{ id: 'inv-1', status: 'issued', credits_invoice_id: null }]
      : { id: 'cn-1', status: 'draft', credits_invoice_id: 'inv-1' }))
    const { result } = renderHook(() => useRefundCreditNote('so-1'), { wrapper })
    await waitFor(() => expect(result.current.invoiceIssued).toBe(true))

    await act(async () => { await result.current.make!('r-1') })

    expect(writes).toEqual(['POST /api/v1/sales-order-refunds/r-1/credit-note'])
    expectWritesCoveredBy('salesOrders.makeRefundCreditNote', writes)
    expect(where).toBe('/invoices/cn-1')
  })
})
