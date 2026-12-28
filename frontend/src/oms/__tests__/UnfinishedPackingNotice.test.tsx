// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { UnfinishedPackingNotice } from '../UnfinishedPackingNotice'

describe('UnfinishedPackingNotice', () => {
  it('links to the packing the order shipped from unfinished', () => {
    render(<MemoryRouter><UnfinishedPackingNotice sessionId="ps-1" /></MemoryRouter>)

    expect(screen.getByRole('status')).toHaveTextContent(/shipped while still being packed/i)
    expect(screen.getByRole('link', { name: 'Finish packing' })).toHaveAttribute('href', '/packing/ps-1')
  })

  it('shows nothing without such a packing', () => {
    const { container } = render(<MemoryRouter><UnfinishedPackingNotice sessionId={null} /></MemoryRouter>)

    expect(container).toBeEmptyDOMElement()
  })
})
