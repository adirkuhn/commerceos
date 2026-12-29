import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useLocation, useNavigate } from 'react-router-dom'
import { subPathSegments } from '../routes'
import { InvoiceTabs } from '../invoices/InvoiceTabs'
import { RecurringRoute } from '../invoices/recurring/RecurringRoute'
import { useAuth } from '../auth/AuthContext'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import { apiErrorText } from '../api/apiErrorText'
import { NEW_RECORD, useRoutedEditor } from '../routing/useRoutedEditor'
import { useStackNavigation } from '../routing/useStackNavigation'
import { getInvoice } from '../invoices/api'
import { InvoiceEditor } from '../invoices/InvoiceEditor'
import { ExternalInvoiceEditor } from '../invoices/ExternalInvoiceEditor'
import { InvoiceList } from '../invoices/InvoiceList'
import { InvoiceView } from '../invoices/InvoiceView'
import { InvoiceDuplicates } from '../invoices/InvoiceDuplicates'
import { PastOrdersInvoicing } from '../invoices/PastOrdersInvoicing'
import type { Invoice, SendMethod } from '../invoices/types'
import { entityPath } from '../entities/entityTypes'

// Sales invoices: the list at /invoices, a new draft at /invoices/new, an
// invoice at /invoices/<id> -- editable while a draft, fixed once issued.
// An invoice made elsewhere is recorded at /invoices/external/new and
// changed at /invoices/external/<id>. Past paid orders without an
// invoice are invoiced in bulk at /invoices/from-orders (#326).
export default function Invoices() {
  const { token } = useAuth()
  // The role guard's rules for these actions (backend route_access.go).
  const canCreate = useCanWrite(actionRules('invoices.create'))
  const canRecordExternal = useCanWrite(actionRules('invoices.external'))
  const canInvoicePastOrders = useCanWrite(actionRules('invoices.fromOrders'))
  const { editingId, openNew, openEdit, close, showSaved } = useRoutedEditor('/invoices')
  const { open } = useStackNavigation()
  // A new draft's first save moves the URL to its id; the editor stays as
  // it is (same key) rather than loading the draft again.
  const [createdId, setCreatedId] = useState<string | null>(null)
  const key = editingId !== null && editingId === createdId ? NEW_RECORD : editingId
  const location = useLocation()
  const navigate = useNavigate()
  const [section, recurringId] = subPathSegments(location.pathname, '/invoices')

  if (section === 'external') {
    return <ExternalRoute token={token ?? ''} id={recurringId && recurringId !== 'new' ? recurringId : null}
      onSaved={inv => navigate(`/invoices/${encodeURIComponent(inv.id)}`, { replace: true })}
      onDeleted={() => navigate('/invoices', { replace: true })}
      onClose={() => navigate(recurringId && recurringId !== 'new' ? `/invoices/${encodeURIComponent(recurringId)}` : '/invoices')} />
  }

  if (section === 'from-orders' && canInvoicePastOrders) {
    return <PastOrdersInvoicing token={token ?? ''} />
  }

  if (section === 'recurring') {
    return <RecurringRoute token={token ?? ''} id={recurringId ?? null}
      onOpen={id => navigate(entityPath('recurring-invoice', id))} onList={() => navigate('/invoices/recurring')}
      onOpenInvoice={id => open(`/invoices/${encodeURIComponent(id)}`)} />
  }

  return (
    <div className="flex flex-col h-full">
      {editingId === null && <InvoiceTabs current="invoices" />}
      {editingId === null
        ? <InvoiceList token={token ?? ''} onOpen={id => open(`/invoices/${encodeURIComponent(id)}`)} onNew={canCreate ? () => { setCreatedId(null); openNew() } : undefined}
            onRecordExternal={canRecordExternal ? () => navigate('/invoices/external/new') : undefined}
            onInvoicePastOrders={canInvoicePastOrders ? () => navigate('/invoices/from-orders') : undefined} />
        : <InvoiceRoute key={key} token={token ?? ''} id={editingId === NEW_RECORD ? null : editingId}
            onSaved={inv => { if (editingId === NEW_RECORD) { setCreatedId(inv.id); showSaved(inv.id) } }}
            onIssued={(inv, send) => send ? open(`/invoices/${encodeURIComponent(inv.id)}?send=${send}`) : openEdit(inv.id)} onOpen={id => open(`/invoices/${encodeURIComponent(id)}`)} onClose={close} />}
    </div>
  )
}

function InvoiceRoute({ token, id, onSaved, onIssued, onOpen, onClose }: {
  token: string
  id: string | null
  onSaved: (inv: Invoice) => void
  onIssued: (inv: Invoice, send?: SendMethod) => void
  onOpen: (id: string) => void
  onClose: () => void
}) {
  const { t } = useTranslation('invoices')
  const navigate = useNavigate()
  const [invoice, setInvoice] = useState<Invoice | null>(null)
  const [error, setError] = useState('')
  // mergedIn counts merges into this invoice: a draft's editor starts
  // again from what the merge filled in.
  const [mergedIn, setMergedIn] = useState(0)

  useEffect(() => {
    if (id === null || invoice?.id === id) return
    let live = true
    getInvoice(token, id)
      .then(inv => { if (live) setInvoice(inv) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('editor.loadFailed')) })
    return () => { live = false }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- an invoice already shown is not loaded again
  }, [token, id, t])

  if (error) return <p role="alert" className="p-6 text-sm text-danger">{error}</p>
  if (id !== null && invoice === null) return <p className="p-6 text-sm text-ink-4">{t('list.title')}…</p>
  // Merged away: the invoice kept is shown instead; kept: shown again.
  const merged = (keepId: string, dropId: string) => {
    if (dropId === id) {
      navigate(`/invoices/${encodeURIComponent(keepId)}`, { replace: true })
      return
    }
    getInvoice(token, keepId)
      .then(inv => { setInvoice(inv); setMergedIn(n => n + 1) })
      .catch(e => setError(apiErrorText(e) ?? t('editor.loadFailed')))
  }
  return (
    <div className="flex flex-col h-full">
      {id !== null && <InvoiceDuplicates token={token} only={id} onMerged={merged} />}
      <div className="flex-1 min-h-0">
        {invoice?.status === 'issued'
          ? <InvoiceView token={token} invoice={invoice} onChange={setInvoice} onOpen={onOpen} onClose={onClose} />
          : (
            <InvoiceEditor key={mergedIn} token={token} invoice={invoice}
              onSaved={inv => { setInvoice(inv); onSaved(inv) }}
              onIssued={(inv, send) => { setInvoice(inv); onIssued(inv, send) }}
              onDeleted={onClose} onClose={onClose} />
          )}
      </div>
    </div>
  )
}

function ExternalRoute({ token, id, onSaved, onDeleted, onClose }: {
  token: string
  id: string | null
  onSaved: (inv: Invoice) => void
  onDeleted: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('invoices')
  const [invoice, setInvoice] = useState<Invoice | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    if (id === null) return
    let live = true
    getInvoice(token, id)
      .then(inv => { if (live) setInvoice(inv) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('editor.loadFailed')) })
    return () => { live = false }
  }, [token, id, t])

  if (error) return <p role="alert" className="p-6 text-sm text-danger">{error}</p>
  if (id !== null && invoice === null) return <p className="p-6 text-sm text-ink-4">{t('list.title')}…</p>
  return <ExternalInvoiceEditor token={token} invoice={invoice} onSaved={onSaved} onDeleted={onDeleted} onClose={onClose} />
}
