// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import { useState } from 'react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { MonthYearSelect } from '../MonthYearSelect'

function show(value = '', onChange = vi.fn(), min?: string) {
  render(<><span id="lbl">Start</span><MonthYearSelect value={value} onChange={onChange} labelledBy="lbl" min={min} /></>)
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

  it('offers no month before min', async () => {
    const onChange = show('', vi.fn(), '2025-03')
    const year = screen.getByRole('combobox', { name: 'Year' })
    expect(within(year).queryByRole('option', { name: '2024' })).toBeNull()
    expect(within(year).getByRole('option', { name: '2025' })).toBeInTheDocument()

    const month = screen.getByRole('combobox', { name: 'Month' })
    await userEvent.selectOptions(month, 'February')
    await userEvent.selectOptions(year, '2025')
    expect(onChange).toHaveBeenLastCalledWith('2025-03')
    expect(month).toHaveValue('03')
    expect(within(month).getByRole('option', { name: 'February' })).toBeDisabled()
    expect(within(month).getByRole('option', { name: 'March' })).toBeEnabled()
    await userEvent.selectOptions(month, 'March')
    expect(onChange).toHaveBeenLastCalledWith('2025-03')
    await userEvent.selectOptions(year, '2026')
    expect(within(month).getByRole('option', { name: 'February' })).toBeEnabled()
  })

  // #210: choosing min's year with a later month before it kept the year
  // only until the parent echoed '' back, which cleared both selects.
  it('keeps the year and moves the month up to min when a year makes it too early', async () => {
    const onChange = vi.fn()
    function Parent() {
      const [value, setValue] = useState('2027-01')
      return <><span id="lbl">Start</span>
        <MonthYearSelect value={value} onChange={v => { onChange(v); setValue(v) }} labelledBy="lbl" min="2026-03" /></>
    }
    render(<Parent />)
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Year' }), '2026')
    expect(onChange).toHaveBeenLastCalledWith('2026-03')
    expect(screen.getByRole('combobox', { name: 'Year' })).toHaveValue('2026')
    expect(screen.getByRole('combobox', { name: 'Month' })).toHaveValue('03')
  })
})
