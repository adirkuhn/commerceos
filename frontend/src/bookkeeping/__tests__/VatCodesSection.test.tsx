// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { VatCode } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't' }) }))
vi.mock('../api', () => ({ listVatCodes: vi.fn() }))

import * as api from '../api'
import { VatCodesSection } from '../VatCodesSection'

const code = (over: Partial<VatCode>): VatCode => ({
  id: 'v', key: '', name: '21% VAT', kind: 'sales', rate_basis_points: 2100, boxes: ['1a'], active: true, position: 0, ...over,
})

beforeEach(() => vi.clearAllMocks())

describe('VatCodesSection', () => {
  it('lists the codes by the documents they are for, with rate and return boxes', async () => {
    vi.mocked(api.listVatCodes).mockResolvedValue([
      code({ id: 'a', name: '21% VAT', boxes: ['1a'] }),
      code({ id: 'b', name: 'Exempt from VAT', rate_basis_points: 0, boxes: [], position: 1 }),
      code({ id: 'c', name: '21% VAT on EU purchases', kind: 'purchase', boxes: ['4b', '5b'], position: 2 }),
    ])

    render(<VatCodesSection />)

    const sales = await screen.findByRole('table', { name: 'Sales' })
    expect(within(sales).getByRole('row', { name: /21% VAT 21% 1a/ })).toBeInTheDocument()
    expect(within(sales).getByRole('row', { name: /Exempt from VAT 0% —/ })).toBeInTheDocument()
    const purchases = screen.getByRole('table', { name: 'Purchases' })
    expect(within(purchases).getByRole('row', { name: /21% VAT on EU purchases 21% 4b, 5b/ })).toBeInTheDocument()
    expect(screen.queryByRole('table', { name: 'Journal entries' })).not.toBeInTheDocument()
  })

  it('says when there are none yet', async () => {
    vi.mocked(api.listVatCodes).mockResolvedValue([])

    render(<VatCodesSection />)

    expect(await screen.findByText(/No VAT codes yet/)).toBeInTheDocument()
  })

  it('reports a load failure', async () => {
    vi.mocked(api.listVatCodes).mockRejectedValue(new Error('down'))

    render(<VatCodesSection />)

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
