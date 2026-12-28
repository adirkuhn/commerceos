import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../../components/common/Dialog'
import { AccountSelect } from '../../journal/AccountSelect'
import { Money } from '../../format/amountVisibility'
import { apiErrorText } from '../../api/apiErrorText'
import type { LedgerAccount } from '../../bookkeeping/types'
import { backdrop, overlay, panel, primary, secondary } from '../ui'
import { takesPaymentElsewhere } from './accounts'
import { bookElsewhere } from './api'
import type { WaitingPayment } from './types'

// BookElsewhereDialog books a payment that waits for its bank transaction
// on another account, for money that never comes in a bank account the
// shop has: paid privately by a partner, set off against a loan, a cost.
export function BookElsewhereDialog({ token, payment, accounts, onClose, onBooked }: {
  token: string
  payment: WaitingPayment
  accounts: LedgerAccount[]
  onClose: () => void
  onBooked: () => void
}) {
  const { t } = useTranslation('bank')
  const offered = useMemo(() => accounts.filter(takesPaymentElsewhere), [accounts])
  const [accountId, setAccountId] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await bookElsewhere(token, payment.kind, payment.id, accountId)
      onBooked()
    } catch (err) {
      setError(apiErrorText(err) ?? t('toClassify.failed'))
      setBusy(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!busy} label={t('toClassify.elsewhere.title')}>
      <div className={backdrop} onClick={busy ? undefined : onClose} />
      <form onSubmit={submit} className={`${panel} max-w-md space-y-3`}>
        <h3 className="text-sm font-semibold text-ink">{t('toClassify.elsewhere.title')}</h3>
        <p className="text-xs text-ink-3">
          {t('toClassify.elsewhere.intro', { document: payment.document_label, party: payment.party_name })}{' '}
          <Money minor={payment.money_in_minor} currency={payment.currency} />
        </p>
        <AccountSelect id="elsewhere-account" label={t('toClassify.elsewhere.account')} accounts={offered}
          value={accountId} onChange={setAccountId} disabled={busy} />
        <p className="text-2xs text-ink-4">{t('toClassify.elsewhere.hint')}</p>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" onClick={onClose} disabled={busy} className={secondary}>{t('toClassify.cancel')}</button>
          <button type="submit" disabled={busy || !accountId} className={primary}>{t('toClassify.elsewhere.book')}</button>
        </div>
      </form>
    </Dialog>
  )
}
