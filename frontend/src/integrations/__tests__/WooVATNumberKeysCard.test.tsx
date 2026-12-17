// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { WooVATNumberKeysCard } from '../WooVATNumberKeysCard'
import type { Connection } from '../types'

vi.mock('../api', () => ({ updateConnectionSettings: vi.fn() }))
import * as api from '../api'

const connection: Connection = {
  id: 'conn-1', provider: 'woocommerce', store_url: 'https://shop.example', status: 'connected', created_at: '',
  default_currency: 'EUR', default_warehouse_id: 'wh-1', woo_vat_number_meta_keys: ['_billing_vat_number', '_vat_number'],
}

beforeEach(() => vi.clearAllMocks())

describe('WooVATNumberKeysCard', () => {
  it('shows the keys read today, one per line', () => {
    render(<WooVATNumberKeysCard token="tok" connection={connection} onSaved={vi.fn()} />)
    expect(screen.getByRole('textbox', { name: 'Order fields with the VAT number' })).toHaveValue('_billing_vat_number\n_vat_number')
  })

  it("saves the typed keys with the connection's saved currency and location, and shows the cleaned list", async () => {
    const saved = { ...connection, woo_vat_number_meta_keys: ['_shop_vat_field', '_billing_vat_number'] }
    vi.mocked(api.updateConnectionSettings).mockResolvedValue(saved)
    const onSaved = vi.fn()
    render(<WooVATNumberKeysCard token="tok" connection={connection} onSaved={onSaved} />)
    const box = screen.getByRole('textbox', { name: 'Order fields with the VAT number' })

    await userEvent.clear(box)
    await userEvent.type(box, ' _shop_vat_field {enter}{enter}_billing_vat_number')
    await userEvent.click(screen.getByRole('button', { name: 'Save VAT number fields' }))

    await waitFor(() => expect(api.updateConnectionSettings).toHaveBeenCalledWith(
      'tok', 'conn-1', 'EUR', 'wh-1', null, null, undefined, ['_shop_vat_field', '_billing_vat_number']))
    expect(onSaved).toHaveBeenCalledWith(saved)
    expect(await screen.findByText('Saved.')).toBeInTheDocument()
    expect(box).toHaveValue('_shop_vat_field\n_billing_vat_number')
  })

  it('an emptied list is sent as empty: back to the defaults', async () => {
    vi.mocked(api.updateConnectionSettings).mockResolvedValue(connection)
    render(<WooVATNumberKeysCard token="tok" connection={connection} onSaved={vi.fn()} />)

    await userEvent.clear(screen.getByRole('textbox', { name: 'Order fields with the VAT number' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save VAT number fields' }))

    await waitFor(() => expect(api.updateConnectionSettings).toHaveBeenCalledWith('tok', 'conn-1', 'EUR', 'wh-1', null, null, undefined, []))
  })

  it('shows a failed save inline', async () => {
    vi.mocked(api.updateConnectionSettings).mockRejectedValue(new Error('too many keys'))
    render(<WooVATNumberKeysCard token="tok" connection={connection} onSaved={vi.fn()} />)

    await userEvent.click(screen.getByRole('button', { name: 'Save VAT number fields' }))

    expect(await screen.findByText('too many keys')).toBeInTheDocument()
  })
})
