import { useEffect, useState } from 'react'
import { Navigate, useLocation } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { getTransaction } from '../bank/api'
import { apiErrorText } from '../api/apiErrorText'
import { BANK_TRANSACTION_PATH } from '../entities/entityTypes'
import { transactionOnAccountPath } from '../bank/bankPaths'

type Target = { state: 'loading' } | { state: 'found'; to: string } | { state: 'failed'; message: string }

// A bank transaction is shown on its account's page: /bank/transactions/:id
// looks the transaction up and goes on to its account with it open,
// replacing itself in history so Back skips it.
export default function BankTransactionRedirect() {
  const { token } = useAuth()
  const { t } = useTranslation('entities')
  const id = idFromPath(useLocation().pathname, BANK_TRANSACTION_PATH) ?? ''
  const [target, setTarget] = useState<Target>({ state: 'loading' })

  useEffect(() => {
    if (!token || !id) return
    let live = true
    setTarget({ state: 'loading' })
    getTransaction(token, id).then(
      x => { if (live) setTarget({ state: 'found', to: transactionOnAccountPath(x.account_id, x.id) }) },
      err => { if (live) setTarget({ state: 'failed', message: apiErrorText(err) ?? t('failed') }) },
    )
    return () => { live = false }
  }, [token, id, t])

  if (target.state === 'failed') return <p role="alert" className="p-5 text-xs text-danger">{target.message}</p>
  if (target.state === 'loading') return null
  return <Navigate replace to={target.to} />
}
