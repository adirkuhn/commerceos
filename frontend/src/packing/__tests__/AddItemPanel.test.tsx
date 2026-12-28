// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi } from 'vitest'
import { AddItemPanel } from '../AddItemPanel'
import type { SKUCandidate } from '../../pms/searchCandidates'
import type { SKU } from '../../pms/types'

function renderPanel(resolveCode = vi.fn().mockResolvedValue({ sku_id: 'sku-9', product_name: 'Jam jar', price_minor_units: 450 }), search?: (q: string) => Promise<SKUCandidate[]>) {
  const onAdd = vi.fn()
  const onClose = vi.fn()
  render(<AddItemPanel busy={false} resolveCode={resolveCode} search={search} onAdd={onAdd} onClose={onClose} />)
  return { onAdd, onClose, resolveCode }
}

describe('AddItemPanel', () => {
  it('scans the product, then adds it as a freebie by default', async () => {
    const user = userEvent.setup()
    const { onAdd, resolveCode } = renderPanel()

    await user.type(screen.getByPlaceholderText('Scan or type SKU, barcode or name'), 'JAM-1{Enter}')
    expect(resolveCode).toHaveBeenCalledWith('JAM-1')
    expect(await screen.findByText('Jam jar')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Add to order' }))

    expect(onAdd).toHaveBeenCalledWith({ skuId: 'sku-9', name: 'Jam jar', freebie: true, quantity: 1, priceMinorUnits: undefined })
  })

  it('a paid new item carries its price in minor units', async () => {
    const user = userEvent.setup()
    const { onAdd } = renderPanel()
    await user.type(screen.getByPlaceholderText('Scan or type SKU, barcode or name'), 'JAM-1{Enter}')
    await screen.findByText('Jam jar')

    await user.click(screen.getByRole('button', { name: /New item/ }))
    await user.clear(screen.getByLabelText('Quantity'))
    await user.type(screen.getByLabelText('Quantity'), '2')
    await user.clear(screen.getByLabelText('Price'))
    await user.type(screen.getByLabelText('Price'), '3.99')
    await user.click(screen.getByRole('button', { name: 'Add to order' }))

    expect(onAdd).toHaveBeenCalledWith({ skuId: 'sku-9', name: 'Jam jar', freebie: false, quantity: 2, priceMinorUnits: 399 })
  })

  it('shows an unrecognized code', async () => {
    const user = userEvent.setup()
    renderPanel(vi.fn().mockRejectedValue(new Error('sku not found')))

    await user.type(screen.getByPlaceholderText('Scan or type SKU, barcode or name'), 'NOPE{Enter}')

    expect(await screen.findByRole('alert')).toHaveTextContent('sku not found')
  })

  it('freebie/new item buttons expose which one is active', async () => {
    const user = userEvent.setup()
    renderPanel()
    await user.type(screen.getByPlaceholderText('Scan or type SKU, barcode or name'), 'JAM-1{Enter}')
    await screen.findByText('Jam jar')

    expect(screen.getByRole('button', { name: /Freebie/ })).toHaveAttribute('aria-pressed', 'true')
    await user.click(screen.getByRole('button', { name: /New item/ }))
    expect(screen.getByRole('button', { name: /New item/ })).toHaveAttribute('aria-pressed', 'true')
  })

  // #335: a new item starts from what it sells for today.
  it('prefills the price of a new item from the scan', async () => {
    const user = userEvent.setup()
    const { onAdd } = renderPanel()
    await user.type(screen.getByPlaceholderText('Scan or type SKU, barcode or name'), 'JAM-1{Enter}')
    await screen.findByText('Jam jar')
    await user.click(screen.getByRole('button', { name: /New item/ }))
    expect(screen.getByLabelText('Price')).toHaveValue(4.5)
    await user.click(screen.getByRole('button', { name: 'Add to order' }))
    expect(onAdd).toHaveBeenCalledWith({ skuId: 'sku-9', name: 'Jam jar', freebie: false, quantity: 1, priceMinorUnits: 450 })
  })

  it('a new item at 0 is added as free', async () => {
    const user = userEvent.setup()
    const { onAdd } = renderPanel()
    await user.type(screen.getByPlaceholderText('Scan or type SKU, barcode or name'), 'JAM-1{Enter}')
    await screen.findByText('Jam jar')
    await user.click(screen.getByRole('button', { name: /New item/ }))
    await user.clear(screen.getByLabelText('Price'))
    await user.type(screen.getByLabelText('Price'), '0')
    expect(screen.getByText('At 0 it goes in as a freebie: nothing is charged.')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Add as free' }))
    expect(onAdd).toHaveBeenCalledWith({ skuId: 'sku-9', name: 'Jam jar', freebie: true, quantity: 1, priceMinorUnits: undefined })
  })

  it('searches by name when no code matches, and prices the pick at its sale price', async () => {
    const user = userEvent.setup()
    const sku = { id: 'sku-7', sku_code: 'GUAVA-1', price_minor_units: 599, sale_price_minor_units: 499 } as SKU
    const search = vi.fn().mockResolvedValue([{ sku, productId: 'p-7', productName: 'Guava paste' }])
    const { onAdd } = renderPanel(vi.fn().mockRejectedValue(new Error('sku not found')), search)

    await user.type(screen.getByPlaceholderText('Scan or type SKU, barcode or name'), 'guava{Enter}')
    expect(search).toHaveBeenCalledWith('guava')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    await user.click(await screen.findByRole('button', { name: /Guava paste/ }))
    await user.click(screen.getByRole('button', { name: /New item/ }))
    await user.click(screen.getByRole('button', { name: 'Add to order' }))
    expect(onAdd).toHaveBeenCalledWith({ skuId: 'sku-7', name: 'Guava paste', freebie: false, quantity: 1, priceMinorUnits: 499 })
  })
})
