// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { CustomerLanguages } from '../CustomerLanguages'
import type { Customer, DocumentLanguage } from '../../types'
import { setCustomerLanguages } from '../../api'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'

afterEach(() => vi.unstubAllGlobals())

const invoicing = (language: DocumentLanguage) => ({ attention: '', reminder_email: '', iban: '', payment_term_days: null, language })

function customer(id: string, first: string, language: DocumentLanguage, country = 'NL'): Customer {
  return {
    id, first_name: first, last_name: 'Example', email: `${first.toLowerCase()}@example.com`, client_number: '', customer_type: 'private',
    billing: { country, city: 'Utrecht' }, invoicing: invoicing(language),
  } as unknown as Customer
}

const customers = [customer('c1', 'Ana', ''), customer('c2', 'Bea', 'nl'), customer('c3', 'Cas', '', 'BR')]

function renderBand(list = customers, set: (ids: string[], language: DocumentLanguage) => Promise<unknown> = vi.fn().mockResolvedValue({ customer_ids: ['c1'] }), onSet = vi.fn()) {
  render(
    <MemoryRouter>
      <CustomerLanguages customers={list} set={set} linkTo={id => `/customers/${id}`} onSet={onSet} />
    </MemoryRouter>,
  )
  return { set, onSet }
}

describe('CustomerLanguages', () => {
  it('shows nothing while every customer has a language', () => {
    renderBand([customer('c2', 'Bea', 'nl')])
    expect(screen.queryByRole('region', { name: 'No language set' })).not.toBeInTheDocument()
  })

  it('lists the customers without a language and sets the chosen one for those still ticked', async () => {
    const { set, onSet } = renderBand()

    expect(screen.getByText('No language set (2)')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Review' }))
    expect(screen.getByRole('link', { name: 'Ana Example' })).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Bea Example' })).not.toBeInTheDocument()
    const apply = screen.getByRole('button', { name: 'Set language for 2 customers' })
    expect(apply).toBeDisabled() // no language chosen yet

    await userEvent.click(screen.getByRole('checkbox', { name: 'Cas Example' }))
    await userEvent.selectOptions(screen.getByLabelText('Language'), 'pt-BR')
    await userEvent.click(screen.getByRole('button', { name: 'Set language for 1 customer' }))

    expect(set).toHaveBeenCalledWith(['c1'], 'pt-BR')
    expect(onSet).toHaveBeenCalled()
  })

  it('shows why setting failed', async () => {
    renderBand(customers, vi.fn().mockRejectedValue(new Error('boom')))
    await userEvent.click(screen.getByRole('button', { name: 'Review' }))
    await userEvent.selectOptions(screen.getByLabelText('Language'), 'nl')
    await userEvent.click(screen.getByRole('button', { name: 'Set language for 2 customers' }))
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })

  it('calls only the routes its action lists', async () => {
    const writes = recordWrites(() => ({ customer_ids: ['c1', 'c3'] }))
    renderBand(customers, (ids, language) => setCustomerLanguages('tok', ids, language))
    await userEvent.click(screen.getByRole('button', { name: 'Review' }))
    await userEvent.selectOptions(screen.getByLabelText('Language'), 'en')
    await userEvent.click(screen.getByRole('button', { name: 'Set language for 2 customers' }))
    await vi.waitFor(() => expect(writes).toEqual(['POST /api/v1/customers/bulk/language']))
    expectWritesCoveredBy('customers.setLanguage', writes)
  })
})
