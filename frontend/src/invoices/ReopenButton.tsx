import { useEffect, useId, useState } from 'react'
import clsx from 'clsx'
import { Pencil } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { CodedApiError } from '../api/codedApiError'
import { actionRules } from '../auth/actionRules'
import { useCanWrite } from '../auth/useCanWrite'
import { useConfirm } from '../components/common/useConfirm'
import { getInvoiceReopen, reopenInvoice } from './api'
import type { Invoice } from './types'

// Edit on an issued invoice (#281): one nobody has seen yet goes back to a
// draft that keeps its number. When it cannot, the button stays, disabled,
// and says why (mostly: make a credit note instead).
export function ReopenButton({ token, invoice, onReopened, onError }: {
  token: string
  invoice: Invoice
  onReopened: (inv: Invoice) => void
  onError: (message: string) => void
}) {
  const { t } = useTranslation('invoices')
  const canWrite = useCanWrite(actionRules('invoices.reopen'))
  const { confirm, confirmDialog } = useConfirm()
  const [refusal, setRefusal] = useState<string | null>(null)
  const [checked, setChecked] = useState(false)
  const [busy, setBusy] = useState(false)
  const reasonId = useId()

  useEffect(() => {
    let live = true
    setChecked(false)
    getInvoiceReopen(token, invoice.id)
      .then(c => {
        if (!live) return
        setRefusal(c.allowed ? null : apiErrorText(new CodedApiError(c.code ?? '', c.message ?? '')) ?? c.message ?? t('reopen.unavailable'))
        setChecked(true)
      })
      .catch(() => {
        if (!live) return
        setRefusal(t('reopen.unavailable'))
        setChecked(true)
      })
    return () => { live = false }
  }, [token, invoice.id, invoice.updated_at, t])

  if (!canWrite) return null
  const disabled = !checked || refusal !== null || busy

  const onClick = async () => {
    if (disabled) return
    const ok = await confirm({ title: t('reopen.title', { number: invoice.number }), message: t('reopen.message', { number: invoice.number }),
      confirmLabel: t('reopen.confirm') })
    if (!ok) return
    setBusy(true)
    try {
      onReopened(await reopenInvoice(token, invoice.id))
    } catch (e) {
      onError(apiErrorText(e) ?? t('reopen.failed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <button type="button" onClick={() => { void onClick() }} aria-disabled={disabled}
        title={refusal ?? undefined} aria-describedby={refusal ? reasonId : undefined}
        className={clsx('flex items-center gap-1.5 px-3 py-2 rounded-lg text-xs font-semibold border border-line bg-raised',
          disabled ? 'text-ink-4 cursor-not-allowed' : 'text-ink-2 hover:bg-hover')}>
        <Pencil size={13} aria-hidden />{busy ? t('reopen.busy') : t('reopen.edit')}
      </button>
      {refusal && <span id={reasonId} className="sr-only">{refusal}</span>}
      {confirmDialog}
    </>
  )
}
