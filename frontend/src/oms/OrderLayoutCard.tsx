import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { LayoutPicker } from '../layouts/LayoutPicker'
import { setSalesOrderLayout } from './api'
import { SenderPicker } from '../senders/SenderPicker'
import { setSalesOrderSender } from '../senders/api'
import type { SalesOrder } from './types'

// On a sales order: the layout its confirmation prints in. A change is
// saved at once; it changes only how the order looks on paper.
export function OrderLayoutCard({ token, order }: { token: string; order: SalesOrder }) {
  const { t } = useTranslation(['documents', 'senders'])
  const [value, setValue] = useState<string | null>(order.layout_id ?? null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  async function change(id: string | null) {
    const before = value
    setValue(id)
    setSaving(true)
    setError('')
    try {
      await setSalesOrderLayout(token, order.id, id)
    } catch (e) {
      setValue(before)
      setError(apiErrorText(e) ?? t('layoutFailed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="rounded-lg border border-line bg-raised shadow-panel p-4 space-y-2 text-xs">
      <h3 className="caps-label-widest text-2xs font-bold text-ink">{t('layoutSection')}</h3>
      <LayoutPicker token={token} kind="order" value={value} onChange={change} disabled={saving} id="order-layout" />
      <SenderPicker token={token} id="order-sender" value={order.sender_identity_id ?? null} emptyLabel={t('senders:picker.followWorkflow')}
        onSave={id => setSalesOrderSender(token, order.id, id).then(() => undefined)} />
      {error && <p role="alert" className="text-danger">{error}</p>}
    </div>
  )
}
