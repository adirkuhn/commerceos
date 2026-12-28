// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AddItemSheet } from '../AddItemSheet'
import type { SKU } from '../../pms/types'

const search = vi.fn()
vi.mock('../../pms/searchCandidates', () => ({ searchSKUCandidates: (...a: unknown[]) => search(...a) }))
vi.mock('../../pms/api', () => ({ listProductMedia: vi.fn().mockResolvedValue([]) }))

const jam = { sku: { id: 'sku-jam', sku_code: 'JAM-1', barcode: '8712', price_minor_units: 450 } as SKU, productId: 'p-jam', productName: 'Guava jam' }
const paste = { sku: { id: 'sku-paste', sku_code: 'PASTE-1', price_minor_units: 599, sale_price_minor_units: 499 } as SKU, productId: 'p-paste', productName: 'Guava paste' }

function renderSheet() {
  const onAdd = vi.fn()
  render(<AddItemSheet token="tok" onCancel={vi.fn()} onAdd={onAdd} />)
  return onAdd
}

describe('AddItemSheet', () => {
  beforeEach(() => search.mockReset())

  it('a scanned code that names one product picks it, priced as it sells', async () => {
    const user = userEvent.setup()
    search.mockResolvedValue([jam, paste])
    const onAdd = renderSheet()
    await user.type(screen.getByRole('textbox'), '8712{Enter}')
    expect(await screen.findByText('JAM-1')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /New item/ }))
    expect(screen.getByLabelText(/Price/)).toHaveValue('4.50')
    await user.click(screen.getByRole('button', { name: /^Add/ }))
    expect(onAdd).toHaveBeenCalledWith('sku-jam', 'new_item', 1, 450, 'Guava jam')
  })

  it('a search lists products; a pick starts from its sale price', async () => {
    const user = userEvent.setup()
    search.mockResolvedValue([jam, paste])
    renderSheet()
    await user.type(screen.getByRole('textbox'), 'guava{Enter}')
    await user.click(await screen.findByText('Guava paste'))
    await user.click(screen.getByRole('button', { name: /New item/ }))
    expect(screen.getByLabelText(/Price/)).toHaveValue('4.99')
  })

  it('a new item at 0 is added as free', async () => {
    const user = userEvent.setup()
    search.mockResolvedValue([jam])
    const onAdd = renderSheet()
    await user.type(screen.getByRole('textbox'), 'JAM-1{Enter}')
    await screen.findByText('JAM-1')
    await user.click(screen.getByRole('button', { name: /New item/ }))
    await user.clear(screen.getByLabelText(/Price/))
    await user.type(screen.getByLabelText(/Price/), '0')
    await user.click(screen.getByRole('button', { name: 'Add as free' }))
    expect(onAdd).toHaveBeenCalledWith('sku-jam', 'freebie', 1, undefined, 'Guava jam')
  })
})
