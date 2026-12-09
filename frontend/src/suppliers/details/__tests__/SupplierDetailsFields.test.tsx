// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { SupplierDetailsFields } from '../SupplierDetailsFields'
import { emptyDetails } from '../details'

describe('SupplierDetailsFields', () => {
  it('groups address, tax ids and bank account', () => {
    render(<SupplierDetailsFields value={{ ...emptyDetails(), city: 'Utrecht', iban: 'NL91ABNA0417164300' }} onChange={vi.fn()} />)

    expect(screen.getByRole('group', { name: 'Address' })).toBeInTheDocument()
    expect(screen.getByRole('group', { name: 'Tax and bank' })).toBeInTheDocument()
    expect(screen.getByLabelText('City')).toHaveValue('Utrecht')
    expect(screen.getByLabelText('IBAN')).toHaveValue('NL91ABNA0417164300')
    for (const label of ['Address line 1', 'Address line 2', 'Postcode', 'VAT number', 'KVK number', 'BIC']) {
      expect(screen.getByLabelText(label)).toBeInTheDocument()
    }
  })

  it('reports each change', () => {
    const onChange = vi.fn()
    render(<SupplierDetailsFields value={emptyDetails()} onChange={onChange} />)

    fireEvent.change(screen.getByLabelText('VAT number'), { target: { value: 'NL123456782B01' } })

    expect(onChange).toHaveBeenLastCalledWith({ ...emptyDetails(), vat_number: 'NL123456782B01' })
  })
})
