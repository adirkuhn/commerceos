// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { AppProvider } from '../../context/AppContext'
vi.mock('../../modules/api', () => ({
  listModules: vi.fn().mockResolvedValue([
    { id: 'reports', enabled: true, requires: [], needed_by: [] }, { id: 'financial', enabled: true, requires: [], needed_by: [] },
  ]),
  updateModule: vi.fn(),
}))
import { ModulesProvider } from '../../modules/ModulesProvider'
import { ReportsShell } from '../ReportsShell'

function Where() {
  return <p data-testid="where">{useLocation().pathname}</p>
}

function renderShell(url: string) {
  return render(
    <MemoryRouter initialEntries={[url]}>
      <AppProvider>
        <Routes>
          <Route path="*" element={<><ReportsShell><p>report body</p></ReportsShell><Where /></>} />
        </Routes>
      </AppProvider>
    </MemoryRouter>,
  )
}

describe('ReportsShell', () => {
  it('lists every report grouped by subject, current one marked', () => {
    renderShell('/reports/customer-rfm')

    const nav = screen.getByRole('navigation', { name: 'Reports' })
    expect(nav).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Customers' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Customer Segments (RFM)' })).toHaveAttribute('aria-current', 'page')
    expect(screen.getByText('report body')).toBeInTheDocument()
  })

  it('opens another report from the list', async () => {
    renderShell('/reports/customer-rfm')

    await userEvent.click(screen.getByRole('button', { name: 'Stockout Risk' }))

    expect(screen.getByTestId('where').textContent).toBe('/reports/stockout-risk')
  })
})

describe('ReportsShell financial section', () => {
  it('stays hidden while the Financial module is off', () => {
    renderShell('/reports/customer-rfm')
    expect(screen.queryByRole('heading', { name: 'Financial' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Cash flow' })).not.toBeInTheDocument()
  })

  it('lists the financial reports and links the bookkeeping ones with Financial on', async () => {
    render(
      <MemoryRouter initialEntries={['/reports/cash-flow']}>
        <ModulesProvider token="t">
          <AppProvider>
            <Routes>
              <Route path="*" element={<><ReportsShell><p>report body</p></ReportsShell><Where /></>} />
            </Routes>
          </AppProvider>
        </ModulesProvider>
      </MemoryRouter>,
    )
    expect(await screen.findByRole('heading', { name: 'Financial' })).toBeInTheDocument()
    for (const name of ['Cash flow', 'Revenue and costs', 'Customers and suppliers', 'VAT per code']) {
      expect(screen.getByRole('button', { name })).toBeInTheDocument()
    }
    expect(screen.getByRole('link', { name: /Balance sheet/ })).toHaveAttribute('href', '/bookkeeping/reports')
    expect(screen.getByRole('link', { name: /Audit file/ })).toHaveAttribute('href', '/bookkeeping/reports/auditfile')

    await userEvent.click(screen.getByRole('button', { name: 'VAT per code' }))
    expect(screen.getByTestId('where').textContent).toBe('/reports/vat-by-code')
  })
})
