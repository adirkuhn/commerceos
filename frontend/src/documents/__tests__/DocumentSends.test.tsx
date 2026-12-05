// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { DocumentSends, type DocumentSend } from '../DocumentSends'

const base: DocumentSend = { id: 's-1', method: 'email', scheduled_for: null, sent_at: null, failed_at: null, cancelled_at: null,
  waiting: false, state: 'sent', created_at: '2026-12-05T10:00:00Z' }

function renderSends(list: DocumentSend[]) {
  render(<DocumentSends testId="sends" list={async () => list} cancel={async () => list[0]} />)
}

describe('document sends', () => {
  it('says when an email failed, is going, or may not have gone -- and offers no cancel for them', async () => {
    renderSends([
      { ...base, id: 'f', state: 'failed', failed_at: '2026-12-05T10:01:00Z' },
      { ...base, id: 'g', state: 'sending' },
      { ...base, id: 'u', state: 'unknown' },
    ])

    const items = (await screen.findByTestId('sends')).querySelectorAll('li')
    expect(items[0]).toHaveTextContent(/^Email failed .*Send it again\.$/)
    expect(items[0]).toHaveAttribute('data-state', 'failed')
    expect(items[1]).toHaveTextContent('Sending now…')
    expect(items[2]).toHaveTextContent(/Not sure it went .*Check with the customer before sending again\./)
    expect(screen.queryByRole('button', { name: 'Cancel' })).not.toBeInTheDocument()
  })
})
