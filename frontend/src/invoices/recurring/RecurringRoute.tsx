import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { InvoiceTabs } from '../InvoiceTabs'
import { getRecurring } from './api'
import { RecurringEditor } from './RecurringEditor'
import { RecurringList } from './RecurringList'
import type { RecurringInvoice } from './types'

// /invoices/recurring (the list), /invoices/recurring/new and
// /invoices/recurring/<id>.
export function RecurringRoute({ token, id, onOpen, onList, onOpenInvoice }: {
  token: string
  id: string | null
  onOpen: (id: string) => void
  onList: () => void
  onOpenInvoice: (id: string) => void
}) {
  const { t } = useTranslation('invoices')
  const [loaded, setLoaded] = useState<RecurringInvoice | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    setError('')
    if (!id || id === 'new' || loaded?.id === id) return
    let live = true
    getRecurring(token, id).then(r => { if (live) setLoaded(r) }).catch(e => { if (live) setError(apiErrorText(e) ?? t('recurring.loadFailed')) })
    return () => { live = false }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- one already shown is not loaded again
  }, [token, id, t])

  if (!id) {
    return (
      <div className="flex flex-col h-full">
        <InvoiceTabs current="recurring" />
        <RecurringList token={token} onOpen={onOpen} onNew={() => onOpen('new')} />
      </div>
    )
  }
  if (error) return <p role="alert" className="p-6 text-sm text-danger">{error}</p>
  if (id !== 'new' && loaded?.id !== id) return <p className="p-6 text-sm text-ink-4">{t('recurring.loading')}</p>
  return (
    <RecurringEditor key={id} token={token} recurring={id === 'new' ? null : loaded}
      onSaved={r => { setLoaded(r); if (id === 'new') onOpen(r.id) }}
      onDeleted={onList} onClose={onList} onOpenInvoice={onOpenInvoice} />
  )
}
