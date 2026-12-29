import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import type { Connection, WhatsAppLinkState } from './types'
import { useWhatsAppLink } from './hooks/useWhatsAppLink'

const TONE: Record<WhatsAppLinkState, string> = {
  linked: 'text-success bg-green-500/10',
  waiting_qr: 'text-warning bg-amber-500/10',
  unlinked: 'text-danger bg-red-500/10',
  wrong_key: 'text-danger bg-red-500/10',
  unreachable: 'text-warning bg-amber-500/10',
}

// The WhatsApp card's live line (#368): whether the phone is really linked,
// read from the gateway, and the linked number against the saved one.
export function WhatsAppLinkStatus({ connection, onNumberSaved }: { connection: Connection; onNumberSaved: () => void }) {
  const { t } = useTranslation('integrations')
  const { link, error, filled, saving, canSetNumber, useLinked } = useWhatsAppLink(connection.id, onNumberSaved)

  if (error) return <p role="alert" className="mt-2 text-2xs px-2 py-1 rounded-lg text-danger bg-red-500/10">{error}</p>
  if (!link) return <p className="mt-2 text-2xs text-ink-4">{t('whatsappLink.checking')}</p>

  return (
    <div className="mt-2 space-y-1">
      <p className={clsx('text-2xs px-2 py-1 rounded-lg', TONE[link.state])}>
        {t(`whatsappLink.state.${link.state}`)}
        {link.state === 'unlinked' && link.reason && <span className="block text-ink-4">{t('whatsappLink.reason', { reason: link.reason })}</span>}
      </p>
      {filled && link.linked_phone_e164 && (
        <p className="text-2xs text-ink-4">{t('whatsappLink.filled', { phone: `+${link.linked_phone_e164}` })}</p>
      )}
      {link.number_differs && link.linked_phone_e164 && (
        <div className="text-2xs px-2 py-1 rounded-lg text-warning bg-amber-500/10">
          <p>{t('whatsappLink.differs', { saved: `+${link.saved_phone_e164}`, linked: `+${link.linked_phone_e164}` })}</p>
          {canSetNumber && (
            <button type="button" onClick={() => void useLinked()} disabled={saving}
              className="mt-1 underline hover:no-underline disabled:opacity-50">
              {t('whatsappLink.useLinked')}
            </button>
          )}
        </div>
      )}
      {link.admin_key_refused && <p className="text-2xs text-danger">{t('whatsappLink.adminKeyRefused')}</p>}
    </div>
  )
}
