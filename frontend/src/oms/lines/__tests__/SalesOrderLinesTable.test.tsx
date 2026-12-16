// @vitest-environment jsdom
import { render as rtlRender, screen, within } from '@testing-library/react'
import type { ReactElement } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect, vi } from 'vitest'
import { expectHoverCard } from '../../../test/hoverCard'
import { SalesOrderLinesTable } from '../SalesOrderLinesTable'
import type { SalesOrderLineItem } from '../../types'
import { change } from '../../lineChanges/__tests__/fixtures'

const woo: SalesOrderLineItem = {
  id: 'li-caldo', sku_id: 'sku-1', name: 'Caldo de Cana', sku_code: 'CAL-1', barcode: '', quantity: 3, price_minor_units: 458,
  subtotal_minor_units: 1373, subtotal_tax_minor_units: 124, total_minor_units: 1373, total_tax_minor_units: 124,
  total_excl_tax_minor_units: 1373, total_incl_tax_minor_units: 1497,
}

vi.mock('../../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))

// Lines link to their SKUs, so they render under a router.
const render = (ui: ReactElement) => rtlRender(<MemoryRouter>{ui}</MemoryRouter>)

describe('SalesOrderLinesTable', () => {
  it('links a line to its SKU with the SKU’s card; an unlinked line is plain text', async () => {
    render(<SalesOrderLinesTable lines={[woo, { ...woo, id: 'li-loose', sku_id: null, name: 'Loose item' }]} changesByLine={new Map()} currency="EUR" />)

    expect(screen.getByRole('link', { name: 'Caldo de Cana' })).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(screen.getByText('Caldo de Cana'), '/skus/sku-1')
    expect(screen.queryByRole('link', { name: 'Loose item' })).toBeNull()
  })

  it('shows each line as on paper: quantity, unit price, VAT rate and amount without VAT', () => {
    render(<SalesOrderLinesTable lines={[woo]} changesByLine={new Map()} currency="EUR" />)

    for (const header of ['Description', 'Qty', 'Unit price', 'VAT', 'Amount']) expect(screen.getByRole('columnheader', { name: header })).toBeInTheDocument()
    const row = screen.getByRole('row', { name: /Caldo de Cana/ })
    const cells = within(row).getAllByRole('cell')
    expect(cells[1]).toHaveTextContent(/^3$/)
    expect(cells[2]).toHaveTextContent(/4[.,]58/)
    expect(cells[3]).toHaveTextContent('9%')
    expect(cells[4]).toHaveTextContent(/13[.,]73/)
  })

  it('shows unit price and amount with VAT when the order was entered with prices including VAT', () => {
    const inclusive = { ...woo, total_includes_tax: true, total_minor_units: 1497 }
    render(<SalesOrderLinesTable lines={[inclusive]} changesByLine={new Map()} currency="EUR" />)

    for (const header of ['Unit price incl. VAT', 'Amount incl. VAT']) expect(screen.getByRole('columnheader', { name: header })).toBeInTheDocument()
    const cells = within(screen.getByRole('row', { name: /Caldo de Cana/ })).getAllByRole('cell')
    expect(cells[2]).toHaveTextContent(/4[.,]99/)
    expect(cells[3]).toHaveTextContent('9%')
    expect(cells[4]).toHaveTextContent(/14[.,]97/)
  })

  it('shows the rate of the line’s VAT code, not one worked out from its rounded amounts', () => {
    // 2 x €1.00 at 9%: €0.18 VAT in €2.00, which works out to 10%.
    const till = { ...woo, quantity: 2, total_includes_tax: true, total_minor_units: 200, total_tax_minor_units: 18,
      total_excl_tax_minor_units: 182, total_incl_tax_minor_units: 200, vat_code_id: 'sales-low' }
    const rateOf = (rates?: Map<string, number>) => {
      const { unmount } = render(<SalesOrderLinesTable lines={[till]} changesByLine={new Map()} currency="EUR" rates={rates} />)
      const text = within(screen.getByRole('row', { name: /Caldo de Cana/ })).getAllByRole('cell')[3].textContent
      unmount()
      return text
    }

    expect(rateOf(new Map([['sales-low', 900]]))).toBe('9%')
    expect(rateOf(), 'codes not in yet: worked out from the amounts').toBe('10%')
    expect(rateOf(new Map([['other', 900]])), 'a code the shop no longer has').toBe('10%')
  })

  it('shows no rate for a line without an amount', () => {
    render(<SalesOrderLinesTable lines={[{ ...woo, total_excl_tax_minor_units: 0, total_incl_tax_minor_units: 0, total_tax_minor_units: 0 }]} changesByLine={new Map()} currency="EUR" />)

    const cells = within(screen.getByRole('row', { name: /Caldo de Cana/ })).getAllByRole('cell')
    expect(cells[3]).toHaveTextContent('—')
  })

  it('shows what picking and packing changed under the line', () => {
    render(<SalesOrderLinesTable lines={[woo]} currency="EUR"
      changesByLine={new Map([['li-caldo', [change({ action: 'refund', quantity: 3, amount_minor_units: 1497 })]]])} />)

    expect(screen.getByText(/Refunded 3/)).toHaveTextContent(/14[.,]97/)
  })

  it('flags a line not linked to a product', () => {
    render(<SalesOrderLinesTable lines={[{ ...woo, sku_id: null }]} changesByLine={new Map()} currency="EUR" />)

    expect(screen.getByText('Not linked to a product yet')).toBeInTheDocument()
  })
})
