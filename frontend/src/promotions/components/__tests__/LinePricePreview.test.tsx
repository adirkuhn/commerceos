// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, it, expect } from 'vitest'
import { LinePricePreview } from '../LinePricePreview'

const euro = (amount: string) => `€${amount}`

describe('LinePricePreview', () => {
  it('shows an amount off as regular → resulting price', () => {
    render(<LinePricePreview type="fixed_amount" value={599} regular={1199} cost={null} currency="EUR" />)
    expect(screen.getByTestId('line-price-preview')).toHaveTextContent(`${euro('11.99')} → ${euro('6.00')}`)
  })

  it('shows a sale price as the new price, capped at the regular price', () => {
    const { rerender } = render(<LinePricePreview type="fixed_price" value={599} regular={1199} cost={null} currency="EUR" />)
    expect(screen.getByTestId('line-price-preview')).toHaveTextContent(`${euro('11.99')} → ${euro('5.99')}`)

    rerender(<LinePricePreview type="fixed_price" value={1500} regular={1199} cost={null} currency="EUR" />)
    expect(screen.getByTestId('line-price-preview')).toHaveTextContent(`${euro('11.99')} → ${euro('11.99')}`)
  })

  it('shows a percentage off', () => {
    render(<LinePricePreview type="percentage" value={2500} regular={1199} cost={null} currency="EUR" />)
    expect(screen.getByTestId('line-price-preview')).toHaveTextContent(`${euro('11.99')} → ${euro('9.00')}`)
  })

  it('warns, without blocking, below cost and under half the price', () => {
    render(<LinePricePreview type="fixed_amount" value={800} regular={1199} cost={450} currency="EUR" />)
    expect(screen.getByText(/Below the cost price/)).toBeInTheDocument()
    expect(screen.getByText(/Less than half the regular price/)).toBeInTheDocument()
  })

  it('warns when an amount off takes the whole price', () => {
    render(<LinePricePreview type="fixed_amount" value={1199} regular={1199} cost={null} currency="EUR" />)
    expect(screen.getByText(/Takes the whole price off/)).toBeInTheDocument()
  })

  it('shows nothing until there is a value and a known regular price', () => {
    const { rerender, container } = render(<LinePricePreview type="fixed_amount" value={0} regular={1199} cost={null} currency="EUR" />)
    expect(container).toBeEmptyDOMElement()
    rerender(<LinePricePreview type="fixed_amount" value={500} regular={null} cost={null} currency="EUR" />)
    expect(container).toBeEmptyDOMElement()
  })
})
