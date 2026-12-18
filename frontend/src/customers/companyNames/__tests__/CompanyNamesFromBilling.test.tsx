// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { CompanyNamesFromBilling } from '../CompanyNamesFromBilling'
import type { CompanyNameCandidate } from '../../types'

const candidates: CompanyNameCandidate[] = [
  { id: 'c1', customer_type: 'private', client_number: '7', display_name: 'Jane Doe', email: 'jane@example.com', billing_company: 'Example BV' },
  { id: 'c2', customer_type: 'private', client_number: '8', display_name: 'John Roe', email: '', billing_company: 'Example Supplies' },
]

function renderStrip(load: () => Promise<CompanyNameCandidate[]>, fill = vi.fn().mockResolvedValue([candidates[0]]), onFilled = vi.fn()) {
  const view = render(
    <MemoryRouter>
      <CompanyNamesFromBilling load={load} fill={fill} linkTo={id => `/customers/${id}`} onFilled={onFilled} />
    </MemoryRouter>,
  )
  return { ...view, fill, onFilled }
}

describe('CompanyNamesFromBilling', () => {
  it('shows nothing when no customer is missing a company name', async () => {
    const load = vi.fn().mockResolvedValue([])
    const { container } = renderStrip(load)
    await waitFor(() => expect(load).toHaveBeenCalled())
    expect(container).toBeEmptyDOMElement()
  })

  it('lists the candidates (the dry run) and fills only the ones still ticked', async () => {
    const load = vi.fn().mockResolvedValueOnce(candidates).mockResolvedValue([candidates[1]])
    const { fill, onFilled } = renderStrip(load)

    expect(await screen.findByText('Company name from billing company (2)')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Review' }))
    expect(screen.getByText('Example BV')).toBeInTheDocument()
    expect(screen.getByText('Example Supplies')).toBeInTheDocument()
    expect(fill).not.toHaveBeenCalled()

    await userEvent.click(screen.getByRole('checkbox', { name: 'John Roe' }))
    await userEvent.click(screen.getByRole('button', { name: 'Fill 1 company name' }))

    expect(fill).toHaveBeenCalledWith(['c1'])
    expect(onFilled).toHaveBeenCalled()
    expect(await screen.findByText('Company name from billing company (1)')).toBeInTheDocument()
  })

  it('shows why a fill failed', async () => {
    const fill = vi.fn().mockRejectedValue(new Error('boom'))
    renderStrip(vi.fn().mockResolvedValue(candidates), fill)
    await userEvent.click(await screen.findByRole('button', { name: 'Review' }))
    await userEvent.click(screen.getByRole('button', { name: 'Fill 2 company names' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
