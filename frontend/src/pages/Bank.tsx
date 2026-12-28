import { useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '../auth/AuthContext'
import { useCanWrite } from '../auth/useCanWrite'
import { actionRules } from '../auth/actionRules'
import { idFromPath } from '../routes'
import { BankAccountPage } from '../bank/BankAccountPage'
import { BankConnections } from '../bank/BankConnections'
import { ConsentCallback } from '../bank/ConsentCallback'
import { BankAccounts } from '../bank/BankAccounts'
import { BankRules } from '../bank/BankRules'
import { SupplierPayments } from '../bank/SupplierPayments'
import { ProviderPayoutPage } from '../bank/ProviderPayoutPage'
import { bankAccountPath, TO_CLASSIFY_PATH } from '../bank/bankPaths'
import { ToClassifyPage } from '../bank/toClassify/ToClassifyPage'
import { PaymentMovesPage } from '../bank/paymentMoves/PaymentMovesPage'
import { isTenantAdmin } from '../auth/roles'

// Bank: the accounts at /bank, one account at /bank/<id> (?tx=<id> opens
// a transaction to match), the matching rules at /bank/rules, supplier
// payments at /bank/payments (?pay=<ids> opens a batch of those documents),
// what waits on the suspense account at /bank/to-classify (?tab=bank|payments),
// a payment provider's payout at /bank/payouts/<id>, live bank connections
// at /bank/connections (the bank sends the user back to
// /bank/connections/callback), moving booked payments to another account
// at /bank/payment-moves (owners and admins, #325).
export default function Bank() {
  const { token, user } = useAuth()
  const canMove = isTenantAdmin(user?.role)
  // The role guard's rules for adding an account and importing a statement.
  const canAdd = useCanWrite(actionRules('bank.accounts.create'))
  const canImport = useCanWrite(actionRules('bank.import'))
  const location = useLocation()
  const navigate = useNavigate()
  const id = idFromPath(location.pathname, '/bank')
  if (id === 'payments') {
    const pay = new URLSearchParams(location.search).get('pay')
    const pick = pay ? pay.split(',').filter(Boolean) : undefined
    return <SupplierPayments token={token ?? ''} pick={pick} onBack={() => navigate('/bank')} />
  }
  if (id && `/bank/${id}` === TO_CLASSIFY_PATH) {
    return <ToClassifyPage token={token ?? ''} onBack={() => navigate('/bank')} />
  }
  if (id?.startsWith('payouts/')) {
    const payoutId = id.slice('payouts/'.length)
    return <ProviderPayoutPage key={payoutId} token={token ?? ''} id={payoutId}
      onBack={accountId => navigate(accountId ? bankAccountPath(accountId) : '/bank')} />
  }
  if (id === 'connections/callback') {
    return <ConsentCallback token={token ?? ''} search={location.search}
      onDone={notice => navigate('/bank/connections', { replace: true, state: { notice } })} />
  }
  if (id === 'connections') {
    const notice = (location.state as { notice?: string } | null)?.notice
    return <BankConnections token={token ?? ''} notice={notice} onBack={() => navigate('/bank')} />
  }
  if (id === 'payment-moves' && canMove) {
    return <PaymentMovesPage token={token ?? ''} onBack={() => navigate('/bank')} />
  }
  if (id === 'rules') {
    return <BankRules token={token ?? ''} onBack={() => navigate('/bank')} />
  }
  if (id) {
    return <BankAccountPage key={id} token={token ?? ''} id={id} onBack={() => navigate('/bank')} />
  }
  return <BankAccounts token={token ?? ''} onOpen={accountId => navigate(`/bank/${encodeURIComponent(accountId)}`)}
    onRules={() => navigate('/bank/rules')} onPayments={() => navigate('/bank/payments')}
    onToClassify={() => navigate(TO_CLASSIFY_PATH)}
    onConnections={() => navigate('/bank/connections')} canAdd={canAdd} canImport={canImport}
    onMovePayments={canMove ? () => navigate('/bank/payment-moves') : undefined} />
}
