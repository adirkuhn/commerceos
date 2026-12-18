// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { BooksStartPreview, Periods } from '../../journal/types'

vi.mock('../../journal/api', () => ({ previewBooksStart: vi.fn(), setBooksStart: vi.fn() }))
import * as api from '../../journal/api'
import { BooksStartPanel } from '../settings/BooksStartPanel'

const preview = (over: Partial<BooksStartPreview> = {}): BooksStartPreview =>
  ({ entries: 0, vat_periods_filed_elsewhere: 0, own_entries: 0, blockers: [], ...over })
const after = { books_from: '2026-01-01' } as Periods
const onPeriods = vi.fn()

function show(from = '', isOwner = true) {
  renderAt(<BooksStartPanel token="t" from={from} isOwner={isOwner} onPeriods={onPeriods} />, '/settings/bookkeeping')
}
// pick chooses month ('YYYY-MM') in the month and year selects.
const pick = (month: string) => {
  const field = screen.getByRole('group', { name: 'Books start on the 1st of' })
  fireEvent.change(within(field).getByRole('combobox', { name: 'Month' }), { target: { value: month.slice(5, 7) } })
  fireEvent.change(within(field).getByRole('combobox', { name: 'Year' }), { target: { value: month.slice(0, 4) } })
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.setBooksStart).mockResolvedValue(after)
})

describe('BooksStartPanel', () => {
  it('shows what goes before it sets the day', async () => {
    vi.mocked(api.previewBooksStart).mockResolvedValue(preview({ entries: 120, vat_periods_filed_elsewhere: 1 }))
    show()
    pick('2026-01')
    await userEvent.click(screen.getByRole('button', { name: 'Set start date' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('120 bookings of older documents will be removed for good')
    expect(dialog).toHaveTextContent('1 VAT period marked as filed elsewhere goes too')
    expect(api.setBooksStart).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Set start date' }))
    await waitFor(() => expect(api.setBooksStart).toHaveBeenCalledWith('t', '2026-01-01'))
    expect(onPeriods).toHaveBeenCalledWith(after)
    expect(await screen.findByRole('status')).toHaveTextContent('Saved')
  })

  it('only offers the first day of a month', async () => {
    vi.mocked(api.previewBooksStart).mockResolvedValue(preview())
    show('2026-01-01')
    // A month and a year, not a type="month" input: Safari and Firefox
    // show that as a text box that takes any text (#180).
    const field = screen.getByRole('group', { name: 'Books start on the 1st of' })
    expect(field.querySelector('input')).toBeNull()
    expect(within(field).getByRole('combobox', { name: 'Month' })).toHaveValue('01')
    expect(within(field).getByRole('combobox', { name: 'Year' })).toHaveValue('2026')
    pick('2026-07')
    await userEvent.click(screen.getByRole('button', { name: 'Set start date' }))
    await waitFor(() => expect(api.previewBooksStart).toHaveBeenCalledWith('t', '2026-07-01'))
  })

  it('changes nothing when cancelled', async () => {
    vi.mocked(api.previewBooksStart).mockResolvedValue(preview({ entries: 2 }))
    show()
    pick('2026-01')
    await userEvent.click(screen.getByRole('button', { name: 'Set start date' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Cancel' }))
    expect(api.setBooksStart).not.toHaveBeenCalled()
  })

  it('says why the books cannot start on a day', async () => {
    vi.mocked(api.previewBooksStart).mockResolvedValue(preview({ own_entries: 3, blockers: ['own_entries', 'vat_filed'] }))
    show()
    pick('2026-01')
    await userEvent.click(screen.getByRole('button', { name: 'Set start date' }))
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('There are 3 entries made by hand')
    expect(alert).toHaveTextContent('A VAT return that would change is filed.')
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it('takes the day away', async () => {
    vi.mocked(api.previewBooksStart).mockResolvedValue(preview())
    show('2026-01-01')
    expect(screen.getByRole('button', { name: 'Set start date' })).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Remove start date' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog).toHaveTextContent('All older documents will be booked again.')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Remove start date' }))
    await waitFor(() => expect(api.setBooksStart).toHaveBeenCalledWith('t', null))
  })

  it('is for the owner only', () => {
    show('2026-01-01', false)
    for (const select of within(screen.getByRole('group', { name: 'Books start on the 1st of' })).getAllByRole('combobox')) expect(select).toBeDisabled()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    expect(screen.getByText("Only the shop's owner can change the day the books start.")).toBeInTheDocument()
  })
})
