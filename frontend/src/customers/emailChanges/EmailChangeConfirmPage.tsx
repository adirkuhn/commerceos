import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { confirmEmailChange } from './emailChangeOnline'

// The page the email to a new address links to (#344): no login. The
// customer confirms with a button, not on opening, so a mail scanner that
// opens links confirms nothing.
export function EmailChangeConfirmPage({ token }: { token: string }) {
  const { t } = useTranslation('customers')
  const [state, setState] = useState<'ready' | 'busy' | 'done'>('ready')
  const [error, setError] = useState('')

  async function confirm() {
    setState('busy')
    setError('')
    try {
      await confirmEmailChange(token)
      setState('done')
    } catch (e) {
      setError(apiErrorText(e) ?? String(e))
      setState('ready')
    }
  }

  return (
    <main className="min-h-screen bg-gray-50">
      <div className="mx-auto max-w-md px-4 py-24 text-center space-y-4">
        <h1 className="text-lg font-semibold text-gray-900">{t('emailChangeOnline.title')}</h1>
        {state === 'done' ? (
          <p role="status" className="text-sm text-gray-600">{t('emailChangeOnline.done')}</p>
        ) : (
          <>
            <p className="text-sm text-gray-600">{t('emailChangeOnline.text')}</p>
            <button type="button" onClick={confirm} disabled={state === 'busy'}
              className="px-4 py-2 rounded-lg bg-gray-900 text-white text-sm font-medium disabled:opacity-50">{t('emailChangeOnline.confirm')}</button>
          </>
        )}
        {error && <p role="alert" className="text-sm text-red-600">{error}</p>}
      </div>
    </main>
  )
}
