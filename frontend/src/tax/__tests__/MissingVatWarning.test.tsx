// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, it, expect } from 'vitest'
import { MissingVatWarning } from '../MissingVatWarning'

describe('MissingVatWarning', () => {
  it('names the products without VAT and links to Settings -> VAT', () => {
    render(<MemoryRouter><MissingVatWarning products={['Flocão de milho', 'Feijão preto']} /></MemoryRouter>)
    expect(screen.getByRole('status')).toHaveTextContent('No VAT for Flocão de milho, Feijão preto')
    expect(screen.getByRole('link', { name: 'Set your VAT in Settings → VAT' })).toHaveAttribute('href', '/settings/vat-codes')
  })

  it('shows nothing when every product has a rate', () => {
    const { container } = render(<MemoryRouter><MissingVatWarning products={[]} /></MemoryRouter>)
    expect(container).toBeEmptyDOMElement()
  })
})
