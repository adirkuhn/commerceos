import { useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { idFromPath } from '../routes'
import { BankAccountPage } from '../bank/BankAccountPage'
import { BankAccounts } from '../bank/BankAccounts'
import { BankRules } from '../bank/BankRules'

// Bank: the accounts at /bank, one account at /bank/<id> (?tx=<id> opens
// a transaction to match), the matching rules at /bank/rules.
export default function Bank() {
  const { token } = useAuth()
  const location = useLocation()
  const navigate = useNavigate()
  const id = idFromPath(location.pathname, '/bank')
  if (id === 'rules') {
    return <BankRules token={token ?? ''} onBack={() => navigate('/bank')} />
  }
  if (id) {
    return <BankAccountPage key={id} token={token ?? ''} id={id} onBack={() => navigate('/bank')} />
  }
  return <BankAccounts token={token ?? ''} onOpen={accountId => navigate(`/bank/${encodeURIComponent(accountId)}`)} onRules={() => navigate('/bank/rules')} />
}
