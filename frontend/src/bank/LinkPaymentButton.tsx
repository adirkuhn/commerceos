import { useContext } from 'react'
import { useTranslation } from 'react-i18next'
import { AuthContext } from '../auth/authContextObject'
import { actionRules, type Action } from '../auth/actionRules'
import { useCanWrite } from '../auth/useCanWrite'

// LinkPaymentButton opens the Link payment dialog, for a user whose rules
// allow matching a bank transaction. Outside a signed-in session (pieces
// rendered on their own) it is not offered.
export function LinkPaymentButton(props: { action: Action; className: string; onClick: () => void }) {
  return useContext(AuthContext) ? <Guarded {...props} /> : null
}

function Guarded({ action, className, onClick }: { action: Action; className: string; onClick: () => void }) {
  const { t } = useTranslation('bank')
  const can = useCanWrite(actionRules(action))
  if (!can) return null
  return <button type="button" onClick={onClick} className={className}>{t('linkPayment.action')}</button>
}
