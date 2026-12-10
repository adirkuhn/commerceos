// @vitest-environment jsdom
import { render, renderHook, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LedgerAccount, VatCode } from '../../../bookkeeping/types'

const api = vi.hoisted(() => ({ listLedgerAccounts: vi.fn() }))
vi.mock('../../../bookkeeping/api', () => api)
const modules = vi.hoisted(() => ({ financial: true }))
vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: (id: string) => id !== 'financial' || modules.financial }) }))

import { LineCategoryPicker } from '../LineCategoryPicker'
import { LineVatPicker, lineVatRate } from '../LineVatPicker'
import { useRevenueAccounts } from '../useRevenueAccounts'

const code = (id: string, name: string, rate: number): VatCode =>
  ({ id, key: '', name, kind: 'sales', rate_basis_points: rate, boxes: [], active: true, position: 0, is_default: false })
const codes = [code('v21', '21% VAT', 2100), code('v9', '9% VAT', 900), code('v0', '0% VAT', 0)]
const account = (id: string, code: string, name: string, over: Partial<LedgerAccount> = {}): LedgerAccount =>
  ({ id, code, name, type: 'revenue', taxonomy: '', role: '', archived: false, ...over })
const accounts = [account('a-sales', '8000', 'Sales', { role: 'sales' }), account('a-food', '8100', 'Food sales'), account('a-svc', '8200', 'Services')]

beforeEach(() => {
  vi.clearAllMocks()
  modules.financial = true
})

describe('LineVatPicker', () => {
  it('finds a code by typing and picks it with the keyboard', async () => {
    const onChange = vi.fn()
    render(<LineVatPicker codes={codes} value="v21" onChange={onChange} label="VAT 1" />)

    const button = screen.getByRole('combobox', { name: 'VAT 1' })
    expect(button).toHaveTextContent('21% VAT')
    expect(button).toHaveAttribute('aria-expanded', 'false')
    await userEvent.click(button)
    expect(button).toHaveAttribute('aria-expanded', 'true')
    await userEvent.type(screen.getByRole('searchbox', { name: 'Find VAT rate' }), '9')
    expect(screen.getAllByRole('option').map(o => o.textContent)).toEqual(['9% VAT'])
    await userEvent.keyboard('{Enter}')

    expect(onChange).toHaveBeenCalledWith('v9')
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
    expect(button).toHaveFocus()
  })

  it('a product line can go back to its product\'s rate', async () => {
    const onChange = vi.fn()
    render(<LineVatPicker codes={codes} value="v9" onChange={onChange} label="VAT of FEI-1" productRate={2100} />)

    await userEvent.click(screen.getByRole('combobox', { name: 'VAT of FEI-1' }))
    await userEvent.click(screen.getByRole('option', { name: "21% (product's)" }))

    expect(onChange).toHaveBeenCalledWith(null)
  })

  it('Escape closes without a change; an empty free line asks for a code', async () => {
    const onChange = vi.fn()
    render(<LineVatPicker codes={codes} value={null} onChange={onChange} label="VAT 1" />)

    const button = screen.getByRole('combobox', { name: 'VAT 1' })
    expect(button).toHaveTextContent('Pick VAT')
    expect(button).toHaveAttribute('aria-invalid', 'true')
    await userEvent.click(button)
    await userEvent.keyboard('{ArrowDown}{Escape}')

    expect(onChange).not.toHaveBeenCalled()
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })

  it('offers OSS codes only on the line that carries one', async () => {
    const oss = { ...code('de19', 'DE 19%', 1900), country: 'DE' }
    const { unmount } = render(<LineVatPicker codes={[...codes, oss]} value="v21" onChange={vi.fn()} label="VAT 1" />)
    await userEvent.click(screen.getByRole('combobox', { name: 'VAT 1' }))
    expect(screen.getAllByRole('option').map(o => o.textContent)).not.toContain('DE 19%')
    unmount()
    render(<LineVatPicker codes={[...codes, oss]} value="de19" onChange={vi.fn()} label="VAT 2" />)
    expect(screen.getByRole('combobox', { name: 'VAT 2' })).toHaveTextContent('DE 19%')
  })

  it('a line is taxed at its own code\'s rate, else its product\'s', () => {
    expect(lineVatRate(codes, 'v9', 2100)).toBe(900)
    expect(lineVatRate(codes, null, 2100)).toBe(2100)
  })
})

describe('LineCategoryPicker', () => {
  it('offers the revenue accounts, the sales account as the standard', async () => {
    const onChange = vi.fn()
    render(<LineCategoryPicker accounts={accounts} value={null} onChange={onChange} label="Category of line 1" />)

    const button = screen.getByRole('combobox', { name: 'Category of line 1' })
    expect(button).toHaveTextContent('Sales (standard)')
    await userEvent.click(button)
    expect(screen.getAllByRole('option').map(o => o.textContent)).toEqual(['Sales (standard)', '8100 Food sales', '8200 Services'])
    await userEvent.click(screen.getByRole('option', { name: '8200 Services' }))

    expect(onChange).toHaveBeenCalledWith('a-svc')
  })
})

describe('useRevenueAccounts', () => {
  it('lists the revenue accounts while bookkeeping is on', async () => {
    api.listLedgerAccounts.mockResolvedValue([...accounts, account('a-rent', '4000', 'Rent', { type: 'expenses' })])

    const { result } = renderHook(() => useRevenueAccounts('t'))

    await waitFor(() => expect(result.current.on).toBe(true))
    expect(result.current.accounts.map(a => a.id)).toEqual(['a-sales', 'a-food', 'a-svc'])
  })

  it('is off, asking nothing, while bookkeeping is off', () => {
    modules.financial = false

    const { result } = renderHook(() => useRevenueAccounts('t'))

    expect(result.current.on).toBe(false)
    expect(api.listLedgerAccounts).not.toHaveBeenCalled()
  })
})
