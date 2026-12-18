// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { MonthYearSelect } from '../MonthYearSelect'

function show(value = '', onChange = vi.fn()) {
  render(<><span id="lbl">Start</span><MonthYearSelect value={value} onChange={onChange} labelledBy="lbl" /></>)
  return onChange
}

describe('MonthYearSelect', () => {
  it('can only make a real month', async () => {
    const onChange = show()
    const group = screen.getByRole('group', { name: 'Start' })
    expect(group.querySelector('input')).toBeNull()
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Month' }), 'July')
    expect(onChange).toHaveBeenLastCalledWith('')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Year' }), '2026')
    expect(onChange).toHaveBeenLastCalledWith('2026-07')
  })

  it('shows the month it is given, even a year outside the list', () => {
    show('1998-03')
    expect(screen.getByRole('combobox', { name: 'Month' })).toHaveValue('03')
    expect(screen.getByRole('combobox', { name: 'Year' })).toHaveValue('1998')
  })

  it('clears when month or year is taken away', async () => {
    const onChange = show('2026-01')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Year' }), '')
    expect(onChange).toHaveBeenLastCalledWith('')
  })
})
