// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { PartyDuplicates } from '../PartyDuplicates'
import { compareField } from '../pairDiff'
import type { DuplicatePair, PartySummary } from '../types'

function party(over: Partial<PartySummary>): PartySummary {
  return {
    id: 'p', name: '', email: '', phone: '', vat_number: '', kvk_number: '', iban: '', address: '', postcode: '',
    city: '', country: '', created_at: '', sources: [], ...over,
  }
}

const pair: DuplicatePair<PartySummary> = {
  keep: party({ id: 'k1', name: 'Bakkerij Zonnig', email: 'info@zonnig.example', city: 'Ede', sources: ['bookkeeping_import'] }),
  drop: party({ id: 'd1', name: 'Bakkerij Zonnig BV', email: 'info@zonnig.example', phone: '+31600000001', sources: ['woocommerce'] }),
  reasons: ['email'],
  strong: true,
}

function renderStrip(load: () => Promise<DuplicatePair<PartySummary>[]>, merge = vi.fn().mockResolvedValue({}), onMerged = vi.fn()) {
  render(
    <MemoryRouter>
      <PartyDuplicates load={load} merge={merge} linkTo={id => `/customers/${id}`} onMerged={onMerged} />
    </MemoryRouter>,
  )
  return { merge, onMerged }
}

describe('PartyDuplicates', () => {
  it('shows nothing when there are no duplicates', async () => {
    const load = vi.fn().mockResolvedValue([])
    const { container } = render(<MemoryRouter><PartyDuplicates load={load} merge={vi.fn()} linkTo={id => id} onMerged={vi.fn()} /></MemoryRouter>)
    await waitFor(() => expect(load).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('counts the pairs and shows them side by side, marking what differs', async () => {
    renderStrip(vi.fn().mockResolvedValue([pair]))
    expect(await screen.findByText('Possible duplicates (1)')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Show' }))
    const row = screen.getByTestId('duplicate-pair')
    expect(within(row).getByText('Same email')).toBeInTheDocument()
    expect(within(row).getByText('Name').closest('tr')).toHaveAttribute('data-state', 'differs')
    expect(within(row).getByText('Email').closest('tr')).toHaveAttribute('data-state', 'same')
    expect(within(row).getByText('Phone').closest('tr')).toHaveAttribute('data-state', 'dropOnly')
    expect(within(row).getByText('Came from').closest('tr')).toHaveTextContent('Bookkeeping import')
    expect(within(row).queryByText('KVK number')).toBeNull()
  })

  it('names a pair proposed on its name alone (#120)', async () => {
    const byName: DuplicatePair<PartySummary> = {
      keep: party({ id: 'k2', name: 'Harbour Paper' }),
      drop: party({ id: 'd2', name: 'Harbour Paper B.V.', vat_number: 'NL123456782B01', postcode: '1011 AB' }),
      reasons: ['name'],
      strong: false,
    }
    renderStrip(vi.fn().mockResolvedValue([byName]))
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))
    expect(within(screen.getByTestId('duplicate-pair')).getByText('Same name, nothing else to compare')).toBeInTheDocument()
  })

  it('says above each column whether it is kept or merged away, the suggested one kept first', async () => {
    renderStrip(vi.fn().mockResolvedValue([pair]))
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))
    const [, left, right] = within(screen.getByTestId('duplicate-pair')).getAllByRole('columnheader')

    expect(within(left).getByRole('radio', { name: 'Keep this one' })).toBeChecked()
    expect(left).toHaveTextContent('Keep')
    expect(within(left).getByRole('link')).toHaveTextContent('Bakkerij Zonnig')
    expect(within(right).getByRole('radio', { name: 'Keep this one' })).not.toBeChecked()
    expect(right).toHaveTextContent('Merge away')
    expect(right).toHaveTextContent('moved to the kept one, then deleted')
  })

  it('keeps the column picked, without moving the columns', async () => {
    renderStrip(vi.fn().mockResolvedValue([pair]))
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))
    const row = screen.getByTestId('duplicate-pair')
    const [, , right] = within(row).getAllByRole('columnheader')

    await userEvent.click(within(right).getByRole('radio', { name: 'Keep this one' }))

    const [, left2, right2] = within(row).getAllByRole('columnheader')
    expect(within(left2).getByRole('link')).toHaveTextContent('Bakkerij Zonnig')
    expect(within(right2).getByRole('link')).toHaveTextContent('Bakkerij Zonnig BV')
    expect(within(right2).getByRole('radio', { name: 'Keep this one' })).toBeChecked()
    expect(left2).toHaveTextContent('Merge away')
    expect(within(row).getByText('Phone').closest('tr')).toHaveAttribute('data-state', 'keepOnly')
  })

  it('has no Not a duplicate button where the list cannot keep pairs apart', async () => {
    renderStrip(vi.fn().mockResolvedValue([pair]))
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))
    expect(screen.queryByRole('button', { name: 'Not a duplicate' })).toBeNull()
  })

  it('merges only after the confirm, keeping the one chosen', async () => {
    const load = vi.fn().mockResolvedValue([pair])
    const { merge, onMerged } = renderStrip(load)
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))
    const [, , right] = within(screen.getByTestId('duplicate-pair')).getAllByRole('columnheader')
    await userEvent.click(within(right).getByRole('radio', { name: 'Keep this one' }))
    await userEvent.click(screen.getByRole('button', { name: 'Merge' }))
    expect(merge).not.toHaveBeenCalled()
    const dialog = await screen.findByRole('alertdialog')
    await userEvent.click(within(dialog).getByRole('button', { name: 'Merge' }))
    await waitFor(() => expect(merge).toHaveBeenCalledWith('d1', 'k1'))
    expect(onMerged).toHaveBeenCalled()
    await waitFor(() => expect(load).toHaveBeenCalledTimes(2))
  })

  it('shows a refused merge in words', async () => {
    const err = Object.assign(new Error('locked'), { code: 'PARTY_MERGE_LOCKED' })
    const { onMerged } = renderStrip(vi.fn().mockResolvedValue([pair]), vi.fn().mockRejectedValue(err))
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))
    await userEvent.click(screen.getByRole('button', { name: 'Merge' }))
    await userEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Merge' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(onMerged).not.toHaveBeenCalled()
  })
})

describe('compareField', () => {
  const f = { key: 'n', label: 'n', value: (p: PartySummary) => p.name }
  it('ignores case and spaces', () => {
    expect(compareField(f, party({ name: 'Ab  C' }), party({ name: 'ab c' }))).toBe('same')
    expect(compareField(f, party({ name: 'A' }), party({}))).toBe('keepOnly')
    expect(compareField(f, party({}), party({}))).toBe('empty')
  })
})
