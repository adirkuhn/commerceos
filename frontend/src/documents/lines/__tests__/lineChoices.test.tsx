// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState, type ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LedgerAccount, VatCode } from '../../../bookkeeping/types'

const api = vi.hoisted(() => ({ getLineUsage: vi.fn(), createVatCode: vi.fn(), listLedgerAccounts: vi.fn() }))
vi.mock('../../../bookkeeping/api', () => api)

import { SearchSelect } from '../../../components/common/SearchSelect'
import { parseRate } from '../AddVatCodeDialog'
import { LineCategoryPicker } from '../LineCategoryPicker'
import { LineChoicesProvider } from '../LineChoices'
import { LineVatPicker } from '../LineVatPicker'
import { InvoiceLinesEditor } from '../../../invoices/InvoiceLinesEditor'
import { newLine, type DraftLine } from '../../../invoices/draft'

const code = (id: string, name: string, rate: number, is_default = false): VatCode =>
  ({ id, key: '', name, kind: 'sales', rate_basis_points: rate, boxes: [], active: true, position: 0, is_default })
const codes = [code('v21', '21% VAT', 2100, true), code('v9', '9% VAT', 900), code('v0', '0% VAT', 0)]
const accounts: LedgerAccount[] = [
  { id: 'a-sales', code: '8000', name: 'Sales', type: 'revenue', taxonomy: '', role: 'sales', archived: false },
  { id: 'a-food', code: '8100', name: 'Food sales', type: 'revenue', taxonomy: '', role: '', archived: false },
]

const shop = (canAddVat = true) => ({ children }: { children: ReactNode }) =>
  <LineChoicesProvider token="t" canAddVat={canAddVat}>{children}</LineChoicesProvider>

beforeEach(() => {
  vi.clearAllMocks()
  api.getLineUsage.mockResolvedValue({ vat_code_ids: ['v9', 'v0'], category_ids: ['a-food', ''] })
})

describe('SearchSelect', () => {
  const options = [{ id: 'a', label: 'Apple' }, { id: 'b', label: 'Banana' }, { id: 'c', label: 'Cherry' }]

  it('shows the featured options first under their heading, then all, then the action', async () => {
    const onAction = vi.fn()
    render(<SearchSelect value="b" options={options} onChange={() => {}} label="Fruit" searchLabel="Find fruit" noMatches="None"
      featured={{ label: 'Most used', ids: ['c', 'gone'] }} action={{ label: 'Add fruit', onSelect: onAction }} />)

    await userEvent.click(screen.getByRole('combobox', { name: 'Fruit' }))

    const group = screen.getByRole('group', { name: 'Most used' })
    expect(within(group).getAllByRole('option').map(o => o.textContent)).toEqual(['Cherry'])
    expect(screen.getAllByRole('option').map(o => o.textContent)).toEqual(['Cherry', 'Apple', 'Banana', 'Cherry', 'Add fruit'])
    await userEvent.keyboard('{ArrowDown}{ArrowDown}{ArrowDown}{Enter}')
    expect(onAction).toHaveBeenCalled()
  })

  it('searching shows only the matches, without the featured group', async () => {
    const onChange = vi.fn()
    render(<SearchSelect value="" options={options} onChange={onChange} label="Fruit" searchLabel="Find fruit" noMatches="None"
      featured={{ label: 'Most used', ids: ['c'] }} />)

    await userEvent.click(screen.getByRole('combobox', { name: 'Fruit' }))
    await userEvent.type(screen.getByRole('searchbox'), 'an')

    expect(screen.queryByRole('group')).not.toBeInTheDocument()
    expect(screen.getAllByRole('option').map(o => o.textContent)).toEqual(['Banana'])
    await userEvent.keyboard('{Enter}')
    expect(onChange).toHaveBeenCalledWith('b')
  })
})

describe('line pickers in a shop', () => {
  it('offer the most used VAT codes and categories first', async () => {
    render(<><LineVatPicker codes={codes} value="v21" onChange={() => {}} label="VAT 1" />
      <LineCategoryPicker accounts={accounts} value={null} onChange={() => {}} label="Category 1" /></>, { wrapper: shop() })

    await waitFor(() => expect(api.getLineUsage).toHaveBeenCalledTimes(1))
    await userEvent.click(screen.getByRole('combobox', { name: 'VAT 1' }))
    expect(within(await screen.findByRole('group', { name: 'Most used' })).getAllByRole('option').map(o => o.textContent)).toEqual(['9% VAT', '0% VAT'])
    await userEvent.keyboard('{Escape}')

    await userEvent.click(screen.getByRole('combobox', { name: 'Category 1' }))
    expect(within(screen.getByRole('group', { name: 'Most used' })).getAllByRole('option').map(o => o.textContent)).toEqual(['8100 Food sales', 'Sales (standard)'])
  })

  it('adds a VAT rate from the picker and picks it', async () => {
    api.createVatCode.mockResolvedValue(code('v13', '13% VAT', 1300))
    const onChange = vi.fn()
    render(<LineVatPicker codes={codes} value={null} onChange={onChange} label="VAT 1" />, { wrapper: shop() })

    await userEvent.click(screen.getByRole('combobox', { name: 'VAT 1' }))
    await userEvent.click(screen.getByRole('option', { name: 'Add VAT rate…' }))
    const dialog = screen.getByRole('dialog', { name: 'Add VAT rate' })
    await userEvent.type(within(dialog).getByLabelText('Rate (%)'), '13')
    expect(within(dialog).getByLabelText('Name')).toHaveAttribute('placeholder', '13% VAT')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Add' }))

    await waitFor(() => expect(onChange).toHaveBeenCalledWith('v13'))
    expect(api.createVatCode).toHaveBeenCalledWith('t', '13% VAT', 1300)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('says what is wrong with a rate and keeps the dialog open', async () => {
    render(<LineVatPicker codes={codes} value={null} onChange={() => {}} label="VAT 1" />, { wrapper: shop() })

    await userEvent.click(screen.getByRole('combobox', { name: 'VAT 1' }))
    await userEvent.click(screen.getByRole('option', { name: 'Add VAT rate…' }))
    await userEvent.type(screen.getByLabelText('Rate (%)'), '120')
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))

    expect(screen.getByRole('alert')).toHaveTextContent('Enter a rate from 0 to 100')
    expect(api.createVatCode).not.toHaveBeenCalled()
  })

  it('offers no adding to those not allowed to', async () => {
    render(<LineVatPicker codes={codes} value="v21" onChange={() => {}} label="VAT 1" />, { wrapper: shop(false) })

    await userEvent.click(screen.getByRole('combobox', { name: 'VAT 1' }))
    expect(screen.queryByRole('option', { name: 'Add VAT rate…' })).not.toBeInTheDocument()
  })
})

describe('new invoice lines', () => {
  function Editor({ initial }: { initial: DraftLine[] }) {
    const [lines, setLines] = useState(initial)
    return <InvoiceLinesEditor lines={lines} onChange={setLines} vatCodes={codes} accounts={accounts} currency="EUR" errors={{}} />
  }

  it('start at the most used VAT code and category', async () => {
    render(<Editor initial={[newLine()]} />, { wrapper: shop() })

    await waitFor(() => expect(screen.getByRole('combobox', { name: 'VAT 1' })).toHaveTextContent('9% VAT'))
    expect(screen.getByRole('combobox', { name: 'Category of line 1' })).toHaveTextContent('8100 Food sales')
    await userEvent.click(screen.getByRole('button', { name: /Add line/ }))
    expect(screen.getByRole('combobox', { name: 'VAT 2' })).toHaveTextContent('9% VAT')
  })

  it('start at the default code when nothing was used yet', async () => {
    api.getLineUsage.mockResolvedValue({ vat_code_ids: [], category_ids: [] })
    render(<Editor initial={[newLine()]} />, { wrapper: shop() })

    await waitFor(() => expect(screen.getByRole('combobox', { name: 'VAT 1' })).toHaveTextContent('21% VAT'))
  })
})

describe('parseRate', () => {
  it('reads percents as basis points', () => {
    expect(parseRate('21')).toBe(2100)
    expect(parseRate(' 5,5 ')).toBe(550)
    expect(parseRate('5.25')).toBe(525)
    expect(parseRate('0')).toBe(0)
    expect(parseRate('100')).toBe(10000)
    expect(parseRate('100,01')).toBeNull()
    expect(parseRate('abc')).toBeNull()
    expect(parseRate('')).toBeNull()
  })
})
