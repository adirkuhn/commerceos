import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { completeConsent } from './api'

// ConsentCallback (/bank/connections/callback) is where the bank sends the
// user back. It finishes the consent once, then opens the connections with
// what happened.
export function ConsentCallback({ token, search, onDone }: {
  token: string
  search: string
  onDone: (notice: string) => void
}) {
  const { t } = useTranslation('bank')
  const [error, setError] = useState('')
  const started = useRef(false)

  useEffect(() => {
    if (started.current) return
    started.current = true
    const params = new URLSearchParams(search)
    const state = params.get('state') ?? ''
    const code = params.get('code') ?? ''
    if (params.get('error') || !state || !code) {
      setError(t('connections.refused'))
      return
    }
    completeConsent(token, state, code)
      .then(c => onDone(c.offers.length > 0
        ? t('connections.connectedChoose', { bank: c.bank_name, count: c.offers.length })
        : t('connections.connectedAccounts', { bank: c.bank_name, count: c.accounts.length })))
      .catch(e => setError(apiErrorText(e) ?? t('connections.failed')))
  }, [token, search, onDone, t])

  return (
    <div className="flex flex-col items-center justify-center h-full gap-3 p-8 text-xs">
      {error ? (
        <>
          <p role="alert" className="text-danger">{error}</p>
          <button type="button" onClick={() => onDone('')} className="text-accent hover:underline">{t('connections.backToConnections')}</button>
        </>
      ) : <p className="text-ink-3">{t('connections.finishing')}</p>}
    </div>
  )
}
