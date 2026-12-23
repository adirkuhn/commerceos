// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { DocumentsSection } from '../DocumentsSection'
import { CodedApiError } from '../../api/codedApiError'
import type { PurchaseOrderDocument } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../documents/pdf', () => ({ openFileLink: vi.fn() }))
import { openFileLink } from '../../documents/pdf'

const doc: PurchaseOrderDocument = {
  id: '0b7a3a8e-3b0e-4f7e-9d43-1c1f8f6f0a11', purchase_order_id: 'po-1', file_name: 'order.pdf',
  content_type: 'application/pdf', is_potential_duplicate: false, created_at: '',
}

function renderSection() {
  return render(<DocumentsSection documents={[doc]} onDelete={async () => {}} onRefresh={() => {}} />)
}

beforeEach(() => vi.clearAllMocks())

describe('DocumentsSection', () => {
  it('opens a document through its file route, never by a stored URL', async () => {
    vi.mocked(openFileLink).mockResolvedValue()
    renderSection()

    await userEvent.click(screen.getByRole('button', { name: 'order.pdf' }))

    expect(openFileLink).toHaveBeenCalledWith('tok', `/procurement/purchase-order-documents/${doc.id}/file`, 'order.pdf')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('shows why a document could not be opened', async () => {
    vi.mocked(openFileLink).mockRejectedValue(new CodedApiError('PURCHASE_ORDER_DOCUMENT_NOT_FOUND', 'not found'))
    renderSection()

    await userEvent.click(screen.getByRole('button', { name: 'order.pdf' }))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
