// @vitest-environment jsdom
import { render as rtlRender, screen } from '@testing-library/react'
import type { ReactElement } from 'react'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect, vi } from 'vitest'
import { expectHoverCard } from '../../../test/hoverCard'
import { LineChangeNotes, NotAddedExtras } from '../LineChangeNotes'
import { change } from './fixtures'

vi.mock('../../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))

// A substitute's SKU is a link, so notes render under a router.
const render = (ui: ReactElement) => rtlRender(<MemoryRouter>{ui}</MemoryRouter>)

describe('LineChangeNotes', () => {
  it('links the substitute’s SKU code with its card', async () => {
    render(<LineChangeNotes currency="EUR" changes={[change({ sku_id: 'sku-9', sku_code: 'FEP-1' })]} />)

    expect(screen.getByRole('link', { name: 'FEP-1' })).toHaveAttribute('href', '/skus/sku-9')
    await expectHoverCard(screen.getByText('FEP-1'), '/skus/sku-9')
  })

  it('shows which product replaced the line, how much it covers and why', () => {
    render(<LineChangeNotes currency="EUR" changes={[
      change({ product_name: 'Feijão Preto 1kg', variant_name: 'Feijão Preto 1kg', sku_code: 'FEP-1', quantity: 4,
        original_qty_covered: 4, reason: 'out of stock', return_to_stock: true }),
    ]} />)

    expect(screen.getByText(/Replaced by Feijão Preto 1kg × 4/)).toHaveTextContent('Replaced by Feijão Preto 1kg × 4 (FEP-1) · covers 4 of this line')
    expect(screen.getByText(/out of stock/)).toHaveTextContent(/original back to stock/)
  })

  it('shows a refund with the amount it gives back incl. VAT', () => {
    render(<LineChangeNotes currency="EUR" changes={[change({ action: 'refund', quantity: 2, reason: 'damaged', amount_minor_units: 398 })]} />)

    expect(screen.getByText(/Refunded 2/)).toHaveTextContent(/3[.,]98/)
  })

  it('marks free and charged extra items', () => {
    render(<LineChangeNotes currency="EUR" changes={[
      change({ id: 'a', action: 'freebie', reason: 'Guaraná' }),
      change({ id: 'b', action: 'new_item', reason: 'Guaraná', price_minor_units: 150 }),
    ]} />)

    expect(screen.getByText('Extra · free')).toBeInTheDocument()
    expect(screen.getByText('Extra · charged')).toBeInTheDocument()
    expect(screen.queryByText(/“Guaraná”/)).not.toBeInTheDocument()
  })

  it('says when the change was made at picking', () => {
    render(<LineChangeNotes currency="EUR" changes={[change({ step: 'picking' })]} />)

    expect(screen.getByText(/at picking/)).toBeInTheDocument()
  })

  it('renders nothing for an untouched line', () => {
    const { container } = render(<LineChangeNotes currency="EUR" changes={[]} />)
    expect(container).toBeEmptyDOMElement()
  })
})

describe('NotAddedExtras', () => {
  it('lists extras shipped without', () => {
    render(<NotAddedExtras changes={[change({ action: 'freebie', line_item_id: null, product_name: 'Guaraná', variant_name: '', quantity: 1 })]} />)

    expect(screen.getByText('Not added (no stock): Guaraná × 1')).toBeInTheDocument()
  })
})

describe('LineChangeNotes, a substitute shipped without', () => {
  it('says the line was not replaced, not "Replaced by"', () => {
    render(<LineChangeNotes currency="EUR" changes={[change({ shipped_without: true, quantity: 2, return_to_stock: true })]} />)

    expect(screen.queryByText(/Replaced by/)).not.toBeInTheDocument()
    expect(screen.getByText(/Not replaced \(no stock, shipped without\): Feijão Preto 1kg.* × 2/)).toBeInTheDocument()
    expect(screen.queryByText(/original back to stock/)).not.toBeInTheDocument()
  })
})
