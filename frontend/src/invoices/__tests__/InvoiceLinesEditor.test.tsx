// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { pickFrom } from '../../test/searchSelect'
import { InvoiceLinesEditor } from '../InvoiceLinesEditor'
import type { DraftLine } from '../draft'
import type { LedgerAccount, VatCode } from '../../bookkeeping/types'

const codes: VatCode[] = [{ id: 'v21', key: '', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: [], active: true, position: 0, is_default: true }]
const accounts: LedgerAccount[] = [
  { id: 'a-sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales', archived: false },
  { id: 'a-svc', code: '8200', name: 'Services', type: 'revenue', taxonomy: '', role: '', archived: false },
]
const line: DraftLine = { key: 'l1', description: 'Consulting', quantity: '1', unitPrice: '50', vatCodeId: null, productId: null, skuId: null, ledgerAccountId: null }

describe('InvoiceLinesEditor', () => {
  it('picks a line\'s VAT and category', async () => {
    const onChange = vi.fn()
    render(<InvoiceLinesEditor lines={[line]} onChange={onChange} vatCodes={codes} accounts={accounts} currency="EUR" errors={{}} />)

    await pickFrom('Category of line 1', '8200 Services')
    expect(onChange).toHaveBeenLastCalledWith([{ ...line, ledgerAccountId: 'a-svc' }])
    await pickFrom('VAT 1', '21% VAT')
    expect(onChange).toHaveBeenLastCalledWith([{ ...line, vatCodeId: 'v21' }])
  })

  it('shows no category while bookkeeping is off', () => {
    render(<InvoiceLinesEditor lines={[line]} onChange={() => {}} vatCodes={codes} currency="EUR" errors={{}} />)

    expect(screen.queryByRole('combobox', { name: 'Category of line 1' })).not.toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'VAT 1' })).toBeInTheDocument()
  })
})
