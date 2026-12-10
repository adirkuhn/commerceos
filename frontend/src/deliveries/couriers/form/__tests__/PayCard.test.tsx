// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { AmountVisibilityProvider, AMOUNTS_STORAGE_KEY } from '../../../../format/amountVisibility'
import { emptyDraft } from '../../courierForm'
import { PayCard } from '../PayCard'

function storage(value: 'visible' | 'hidden') {
  return { getItem: (key: string) => (key === AMOUNTS_STORAGE_KEY ? value : null), setItem: () => {} }
}

function renderCard(amounts: 'visible' | 'hidden') {
  const draft = { ...emptyDraft('EUR'), fixed: '3', perKm: '0.40', vat: '21' }
  render(
    <AmountVisibilityProvider storage={storage(amounts)}>
      <PayCard draft={draft} set={vi.fn()} vatRates={[21]} disabled={false} />
    </AmountVisibilityProvider>,
  )
}

describe('PayCard example', () => {
  it('shows the worked example while amounts are shown', () => {
    renderCard('visible')
    expect(screen.getByTestId('rate-example')).toHaveTextContent('A 10 km delivery pays €7.00 + €1.47 VAT.')
  })

  it('masks the worked example while amounts are hidden', () => {
    renderCard('hidden')
    const example = screen.getByTestId('rate-example')
    expect(example).toHaveTextContent('€••••')
    expect(example).not.toHaveTextContent('7.00')
    expect(example).not.toHaveTextContent('1.47')
  })
})
