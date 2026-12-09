// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'

vi.mock('../../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: (m: string) => m === 'invoices' }) }))
vi.mock('../../../workflows/api', () => ({ listWorkflows: vi.fn(async () => [
  { id: 'wf-1', name: 'Standard', is_default: true, payment_term_days: 14, payment_texts: {}, standard_payment_texts: {}, created_at: '', updated_at: '' },
  { id: 'wf-2', name: 'Trade', is_default: false, payment_term_days: 60, payment_texts: {}, standard_payment_texts: {}, created_at: '', updated_at: '' },
]) }))
import { CustomerInvoicingFields } from '../CustomerInvoicingFields'
import { emptyInvoicing } from '../invoicing'

describe('CustomerInvoicingFields with Invoices on', () => {
  it('picks the invoice workflow the customer follows, the default when none', async () => {
    const onChange = vi.fn()
    render(<CustomerInvoicingFields value={emptyInvoicing()} onChange={onChange} />)

    const picker = screen.getByLabelText('Workflow')
    expect(picker).toHaveValue('')
    await screen.findByRole('option', { name: 'Trade' })
    expect(screen.getByRole('option', { name: 'Default (Standard)' })).toBeInTheDocument()
    await userEvent.selectOptions(picker, 'wf-2')

    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ workflow_id: 'wf-2' }))
  })
})
