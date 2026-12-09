import { useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { BankAccountPage } from '../bank/BankAccountPage'
import { BankConnections } from '../bank/BankConnections'
import { ConsentCallback } from '../bank/ConsentCallback'
import { BankAccounts } from '../bank/BankAccounts'
import { BankRules } from '../bank/BankRules'
import { SupplierPayments } from '../bank/SupplierPayments'

// Bank: the accounts at /bank, one account at /bank/<id> (?tx=<id> opens
// a transaction to match), the matching rules at /bank/rules, supplier
// payments at /bank/payments (?pay=<ids> opens a batch of those documents),
// live bank connections at /bank/connections (the bank sends the user back
// to /bank/connections/callback).
export default function Bank() {
  const { token } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const id = idFromPath(location.pathname, '/bank')
  if (id === 'payments') {
    const pay = new URLSearchParams(location.search).get('pay')
    const pick = pay ? pay.split(',').filter(Boolean) : undefined
    return <SupplierPayments token={token ?? ''} pick={pick} onBack={() => navigate('/bank')} />
  }
  if (id === 'connections/callback') {
    return <ConsentCallback token={token ?? ''} search={location.search}
      onDone={notice => navigate('/bank/connections', { replace: true, state: { notice } })} />
  }
  if (id === 'connections') {
    const notice = (location.state as { notice?: string } | null)?.notice
    return <BankConnections token={token ?? ''} notice={notice} onBack={() => navigate('/bank')} />
  }
  if (id === 'rules') {
    return <BankRules token={token ?? ''} onBack={() => navigate('/bank')} />
  }
  if (id) {
    return <BankAccountPage key={id} token={token ?? ''} id={id} onBack={() => navigate('/bank')} />
  }
  return <BankAccounts token={token ?? ''} onOpen={accountId => navigate(`/bank/${encodeURIComponent(accountId)}`)}
    onRules={() => navigate('/bank/rules')} onPayments={() => navigate('/bank/payments')}
    onConnections={() => navigate('/bank/connections')} />
}
