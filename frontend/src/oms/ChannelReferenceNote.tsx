import { useTranslation } from 'react-i18next'

interface ChannelReferenceNoteProps {
  reference?: string | null
  className?: string
}

// ChannelReferenceNote is the sales channel's own reference for a line's
// item, as sent with the order (Bol: the offer's reference) -- the
// merchant's internal reference, shown where the item is picked and packed.
export function ChannelReferenceNote({ reference, className = 'text-2xs text-ink-4' }: ChannelReferenceNoteProps) {
  const { t } = useTranslation('orders')
  if (!reference) return null
  return (
    <p className={className} title={t('channelReferenceTooltip')}>
      {t('channelReference', { reference })}
    </p>
  )
}
