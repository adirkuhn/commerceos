// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi } from 'vitest'
import i18next from 'i18next'
import { SettingsNav } from '../SettingsNav'
import type { SectionId } from '../sections'

function setup(shown: (id: SectionId) => boolean = () => true, active: SectionId = 'company') {
  const onSelect = vi.fn()
  render(<SettingsNav active={active} shown={shown} onSelect={onSelect} />)
  return { onSelect }
}

describe('SettingsNav', () => {
  it('shows the sections under their group headings', () => {
    setup()
    const financial = screen.getByRole('group', { name: 'Financial' })
    expect(within(financial).getByRole('button', { name: /Chart of accounts/ })).toBeTruthy()
    expect(within(financial).getByRole('button', { name: /Bank connections/ })).toBeTruthy()
    const data = screen.getByRole('group', { name: 'Data & import' })
    expect(within(data).getByRole('button', { name: /Import from Moneybird/ })).toBeTruthy()
    expect(screen.getAllByRole('group').map(g => g.getAttribute('aria-label'))).toEqual([
      'Company', 'Sales & documents', 'Financial', 'Warehouse', 'Channels & integrations', 'Data & import', 'Account',
    ])
  })

  it('leaves out hidden sections and groups left empty', () => {
    setup(id => !['chart', 'email-in', 'bank-connections', 'moneybird-import', 'custom-fields'].includes(id))
    expect(screen.queryByRole('group', { name: 'Data & import' })).toBeNull()
    expect(screen.queryByRole('button', { name: /Chart of accounts/ })).toBeNull()
    expect(within(screen.getByRole('group', { name: 'Financial' })).getByRole('button', { name: /VAT/ })).toBeTruthy()
  })

  it('marks the open section', () => {
    setup(undefined, 'shipping')
    expect(screen.getByRole('button', { name: /Shipping/ }).getAttribute('aria-current')).toBe('page')
  })

  it('opens a section on click', async () => {
    const { onSelect } = setup()
    await userEvent.click(screen.getByRole('button', { name: /Workflows/ }))
    expect(onSelect).toHaveBeenCalledWith('workflows')
  })

  it('search narrows the list and shows what matched', async () => {
    setup()
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search settings' }), 'iban')
    const results = screen.getAllByRole('option')
    expect(results).toHaveLength(2)
    expect(results[0].textContent).toContain('Company')
    expect(results[0].textContent).toContain('IBAN')
    expect(results[1].textContent).toContain('Sender identities')
    expect(screen.queryByRole('group')).toBeNull()
  })

  it('search never finds a hidden section', async () => {
    setup(id => id !== 'moneybird-import')
    await userEvent.type(screen.getByRole('searchbox', { name: 'Search settings' }), 'moneybird')
    expect(screen.queryAllByRole('option')).toHaveLength(0)
    expect(screen.getByText('No settings match “moneybird”')).toBeTruthy()
  })

  it('Enter opens the first result and clears the search', async () => {
    const { onSelect } = setup()
    const box = screen.getByRole('searchbox', { name: 'Search settings' })
    await userEvent.type(box, 'time zone{Enter}')
    expect(onSelect).toHaveBeenCalledWith('localization')
    expect((box as HTMLInputElement).value).toBe('')
  })

  it('arrow keys move through the results', async () => {
    const { onSelect } = setup()
    const box = screen.getByRole('searchbox', { name: 'Search settings' })
    await userEvent.type(box, 'address')
    const results = screen.getAllByRole('option')
    expect(results.length).toBeGreaterThan(1)
    expect(results[0].getAttribute('aria-selected')).toBe('true')
    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getAllByRole('option')[1].getAttribute('aria-selected')).toBe('true')
    await userEvent.keyboard('{ArrowUp}{ArrowUp}')
    expect(screen.getAllByRole('option')[0].getAttribute('aria-selected')).toBe('true')
    await userEvent.keyboard('{ArrowDown}{Enter}')
    expect(onSelect).toHaveBeenCalledTimes(1)
    expect(onSelect.mock.calls[0][0]).not.toBe(results[0].getAttribute('data-section'))
  })

  it('Escape clears the search', async () => {
    setup()
    const box = screen.getByRole('searchbox', { name: 'Search settings' })
    await userEvent.type(box, 'vat{Escape}')
    expect((box as HTMLInputElement).value).toBe('')
    expect(screen.getAllByRole('group').length).toBe(7)
  })

  it('finds sections in the UI language, accents ignored', async () => {
    await i18next.changeLanguage('pt-BR')
    setup()
    await userEvent.type(screen.getByRole('searchbox', { name: 'Buscar configurações' }), 'fuso horario')
    expect(screen.getAllByRole('option')[0].textContent).toContain('Localização')
  })
})
