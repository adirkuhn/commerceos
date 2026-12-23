import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Image as ImageIcon, ImageOff } from 'lucide-react'
import { openFileLink } from '../documents/pdf'
import { fetchDiscardPhoto } from './api'

interface DiscardPhotoThumbProps {
  token: string
  discardId: string
  hasPhoto: boolean
  alt: string
}

type Pic = { state: 'none' } | { state: 'ready'; url: string } | { state: 'failed' }

const box = 'w-8 h-8 rounded bg-fill flex items-center justify-center'

// A discard's photo, small. Photos are private, so it is read with the
// user's token (an object URL, freed when the row goes) and opens in full
// in a tab by a file link.
export function DiscardPhotoThumb({ token, discardId, hasPhoto, alt }: DiscardPhotoThumbProps) {
  const { t } = useTranslation('inventory')
  const [pic, setPic] = useState<Pic>({ state: 'none' })

  useEffect(() => {
    if (!hasPhoto) return
    let live = true
    let made: string | null = null
    fetchDiscardPhoto(token, discardId).then(
      blob => {
        if (!live) return
        made = URL.createObjectURL(blob)
        setPic({ state: 'ready', url: made })
      },
      () => { if (live) setPic({ state: 'failed' }) },
    )
    return () => {
      live = false
      if (made) URL.revokeObjectURL(made)
    }
  }, [hasPhoto, token, discardId])

  async function openFull() {
    try {
      await openFileLink(token, `/inventory/discards/${discardId}/photo`, 'photo')
    } catch {
      setPic({ state: 'failed' })
    }
  }

  if (pic.state === 'ready') {
    return (
      <button type="button" aria-label={alt} onClick={openFull} className="block rounded focus-visible:ring-2 focus-visible:ring-accent">
        <img src={pic.url} alt={alt} className="w-8 h-8 rounded object-cover" />
      </button>
    )
  }
  if (pic.state === 'failed') {
    return (
      <div className={box} title={t('expiry.photoFailed')}>
        <ImageOff size={12} className="text-danger" aria-hidden />
        <span className="sr-only">{t('expiry.photoFailed')}</span>
      </div>
    )
  }
  return (
    <div className={box}>
      <ImageIcon size={12} className="text-ink-4" />
    </div>
  )
}
