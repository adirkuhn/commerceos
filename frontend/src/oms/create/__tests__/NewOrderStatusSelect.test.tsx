// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { DEFAULT_NEW_ORDER_STATUS, NewOrderStatusSelect } from '../NewOrderStatusSelect'

describe('NewOrderStatusSelect', () => {
  it('offers awaiting payment, paid and pending, awaiting payment by default', () => {
    expect(DEFAULT_NEW_ORDER_STATUS).toBe('awaiting_payment')
    render(<NewOrderStatusSelect value={DEFAULT_NEW_ORDER_STATUS} onChange={vi.fn()} />)

    const select = screen.getByLabelText('Status') as HTMLSelectElement
    expect(Array.from(select.options).map(o => [o.value, o.text])).toEqual([
      ['awaiting_payment', 'Awaiting payment'],
      ['processing', 'Paid'],
      ['pending', 'Pending (stock not taken)'],
    ])
    expect(select.value).toBe('awaiting_payment')
  })

  it('reports the chosen status', () => {
    const onChange = vi.fn()
    render(<NewOrderStatusSelect value="awaiting_payment" onChange={onChange} />)

    fireEvent.change(screen.getByLabelText('Status'), { target: { value: 'processing' } })

    expect(onChange).toHaveBeenCalledWith('processing')
  })
})
