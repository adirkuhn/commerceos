// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { CodedApiError } from '../../api/codedApiError'
import type { SenderIdentity } from '../types'

vi.mock('../api', () => ({ listSenderIdentities: vi.fn() }))
import * as api from '../api'
import { SenderPicker } from '../SenderPicker'
import { EMPTY_SENDER } from '../SenderIdentitiesSection'

const identity = (id: string, name: string, archived = false): SenderIdentity => ({
  ...EMPTY_SENDER, id, trading_name: name, archived_at: archived ? '2026-12-01T00:00:00Z' : null, created_at: '', updated_at: '',
})

const options = () => within(screen.getByLabelText('Sender')).getAllByRole('option').map(o => o.textContent)

function show(props: Partial<Parameters<typeof SenderPicker>[0]> = {}) {
  const onSave = props.onSave ?? vi.fn().mockResolvedValue(undefined)
  render(<MemoryRouter><SenderPicker token="t" value={null} emptyLabel="As its workflow sends" onSave={onSave} {...props} /></MemoryRouter>)
  return onSave
}

describe('SenderPicker', () => {
  it('offers the identities in use, an archived one only when picked', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValue([identity('a', 'Example Market', true), identity('b', 'Example Outlet')])

    show()
    await waitFor(() => expect(options()).toEqual(['As its workflow sends', 'Example Outlet']))
    expect(screen.getByRole('link', { name: /Sender identities/ })).toHaveAttribute('href', '/settings/senders')
  })

  it('keeps showing an archived identity that was picked', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValue([identity('a', 'Example Market', true), identity('b', 'Example Outlet')])

    show({ value: 'a' })
    await waitFor(() => expect(options()).toEqual(['As its workflow sends', 'Example Market (archived)', 'Example Outlet']))
  })

  it('saves a pick at once, and back to what it follows', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValue([identity('b', 'Example Outlet')])
    const onSave = show()
    await waitFor(() => expect(options()).toHaveLength(2))

    await userEvent.selectOptions(screen.getByLabelText('Sender'), 'Example Outlet')
    expect(onSave).toHaveBeenLastCalledWith('b')
    await userEvent.selectOptions(screen.getByLabelText('Sender'), 'As its workflow sends')
    expect(onSave).toHaveBeenLastCalledWith(null)
  })

  it('goes back and says why when the save is refused', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValue([identity('b', 'Example Outlet')])
    show({ onSave: vi.fn().mockRejectedValue(new CodedApiError('SENDER_IDENTITY_ARCHIVED', 'archived')) })
    await waitFor(() => expect(options()).toHaveLength(2))

    await userEvent.selectOptions(screen.getByLabelText('Sender'), 'Example Outlet')

    expect(await screen.findByRole('alert')).toHaveTextContent('This sender identity is archived')
    expect(screen.getByLabelText('Sender')).toHaveValue('')
  })

  it('cannot change once the document went out', async () => {
    vi.mocked(api.listSenderIdentities).mockResolvedValue([identity('b', 'Example Outlet')])
    show({ value: 'b', fixed: true, emptyLabel: 'Company profile' })

    await waitFor(() => expect(options()).toEqual(['Company profile', 'Example Outlet']))
    expect(screen.getByLabelText('Sender')).toBeDisabled()
    expect(screen.getByText('It went out under this sender and keeps it.')).toBeInTheDocument()
  })
})
