// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { DiscardPhotoThumb } from '../DiscardPhotoThumb'

vi.mock('../api', () => ({ fetchDiscardPhoto: vi.fn() }))
vi.mock('../../documents/pdf', () => ({ openFileLink: vi.fn() }))
import { fetchDiscardPhoto } from '../api'
import { openFileLink } from '../../documents/pdf'

const ID = '3f1c2b4a-5d6e-4f70-8a9b-0c1d2e3f4a5b'

beforeEach(() => {
  vi.clearAllMocks()
  URL.createObjectURL = vi.fn(() => 'blob:photo-1')
  URL.revokeObjectURL = vi.fn()
})

describe('DiscardPhotoThumb', () => {
  it('shows the photo read with the token, and frees it when gone', async () => {
    vi.mocked(fetchDiscardPhoto).mockResolvedValue(new Blob(['png'], { type: 'image/png' }))
    const { unmount } = render(<DiscardPhotoThumb token="tok" discardId={ID} hasPhoto alt="Gadget discard photo" />)

    expect(await screen.findByRole('img', { name: 'Gadget discard photo' })).toHaveAttribute('src', 'blob:photo-1')
    expect(fetchDiscardPhoto).toHaveBeenCalledWith('tok', ID)
    unmount()
    expect(URL.revokeObjectURL).toHaveBeenCalledWith('blob:photo-1')
  })

  it('opens the full photo in a tab by its file link', async () => {
    vi.mocked(fetchDiscardPhoto).mockResolvedValue(new Blob(['png'], { type: 'image/png' }))
    vi.mocked(openFileLink).mockResolvedValue()
    render(<DiscardPhotoThumb token="tok" discardId={ID} hasPhoto alt="Gadget discard photo" />)

    await userEvent.click(await screen.findByRole('button', { name: 'Gadget discard photo' }))

    expect(openFileLink).toHaveBeenCalledWith('tok', `/inventory/discards/${ID}/photo`, 'photo')
  })

  it('reads nothing without a photo', () => {
    render(<DiscardPhotoThumb token="tok" discardId={ID} hasPhoto={false} alt="Gadget discard photo" />)
    expect(fetchDiscardPhoto).not.toHaveBeenCalled()
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
  })

  it('says so when the photo cannot be read', async () => {
    vi.mocked(fetchDiscardPhoto).mockRejectedValue(new Error('down'))
    render(<DiscardPhotoThumb token="tok" discardId={ID} hasPhoto alt="Gadget discard photo" />)
    await waitFor(() => expect(screen.getByTitle('Couldn’t load the photo')).toBeInTheDocument())
    expect(screen.queryByRole('img')).not.toBeInTheDocument()
  })
})
