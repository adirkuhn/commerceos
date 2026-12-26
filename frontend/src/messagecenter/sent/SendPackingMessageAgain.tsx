import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../../auth/AuthContext'
import { useCanWrite } from '../../auth/useCanWrite'
import { actionRules } from '../../auth/actionRules'
import { apiErrorText } from '../../api/apiErrorText'
import { resendPackingMessage } from '../../oms/api'

// The trigger of the message about what packing refunded or replaced.
export const PACKING_CHANGES_TRIGGER = 'oms.sales_order.items_changed'

// "Send again" on an order's packing changes message (#297): the message is
// raised again from what the last packing applied and goes out shortly
// after, so the list shows it on its next read.
export function SendPackingMessageAgain({ salesOrderId }: { salesOrderId: string }) {
  const { token } = useAuth()
  const { t } = useTranslation('messages')
  const canSend = useCanWrite(actionRules('salesOrders.resendPackingMessage'))
  const [state, setState] = useState<'idle' | 'sending' | 'sent'>('idle')
  const [error, setError] = useState('')
  if (!canSend) return null

  async function send() {
    setState('sending')
    setError('')
    try {
      await resendPackingMessage(token ?? '', salesOrderId)
      setState('sent')
    } catch (err) {
      setState('idle')
      setError(apiErrorText(err) ?? t('sent.card.sendAgainFailed'))
    }
  }

  if (state === 'sent') return <span role="status" className="text-2xs text-ink-4">{t('sent.card.sentAgain')}</span>
  return (
    <span className="inline-flex items-center gap-2">
      <button type="button" onClick={() => void send()} disabled={state === 'sending'}
        className="text-2xs font-medium text-accent hover:underline disabled:opacity-50">
        {state === 'sending' ? t('sent.card.sendingAgain') : t('sent.card.sendAgain')}
      </button>
      {error && <span role="alert" className="text-2xs text-danger">{error}</span>}
    </span>
  )
}
