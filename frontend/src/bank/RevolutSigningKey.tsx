import { useState } from 'react'
import { Copy, KeyRound, RefreshCw, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import type { BankConnection } from './types'
import { secondary } from './ui'

// RevolutSigningKey shows how a Revolut connection signs its requests.
// With a signing key: its public key to copy into Revolut's API Console,
// and the way to replace or drop it. A connection still waiting for its
// API key says how to make that key with this public key. Without one: a
// button to add it, for a key Revolut made with a signing key.
export function RevolutSigningKey({ connection, busy, onPasteKey, onReplace, onRemove }: {
  connection: BankConnection
  busy: boolean
  onPasteKey: () => void
  onReplace: () => void
  onRemove: () => void
}) {
  const { t } = useTranslation('bank')
  const [copied, setCopied] = useState(false)
  const publicKey = connection.signing_public_key
  const waiting = connection.status === 'pending'
  const id = `signing-key-${connection.id}`

  async function copy() {
    try {
      await navigator.clipboard.writeText(publicKey)
      setCopied(true)
      window.setTimeout(() => setCopied(false), 2000)
    } catch {
      setCopied(false)
    }
  }

  if (!publicKey) {
    return (
      <div className="mt-2 flex flex-wrap items-center gap-2 text-ink-4">
        <button type="button" disabled={busy} onClick={onReplace} className={secondary}>
          <KeyRound size={12} /> {t('connections.signing.add')}
        </button>
        <span className="text-2xs">{t('connections.signing.addHint')}</span>
      </div>
    )
  }

  return (
    <div className="mt-2 rounded-md border border-line p-3">
      <p className="flex items-center gap-1.5 font-medium text-ink"><KeyRound size={12} /> {t('connections.signing.title')}</p>
      <p className="mt-1 text-ink-4">{waiting ? t('connections.signing.stepsPending') : t('connections.signing.text')}</p>
      <label htmlFor={id} className="mt-2 block text-2xs font-medium text-ink-4">{t('connections.signing.publicKey')}</label>
      <textarea id={id} readOnly value={publicKey} rows={3} onFocus={e => e.currentTarget.select()}
        className="w-full resize-none rounded-md border border-line bg-sunken px-2 py-1.5 font-mono text-2xs text-ink" />
      <div className="mt-2 flex flex-wrap items-center gap-2">
        <button type="button" onClick={() => { void copy() }} className={secondary}>
          <Copy size={12} /> {t('connections.signing.copy')}
        </button>
        {copied && <span role="status" className="text-success">{t('connections.signing.copied')}</span>}
        {waiting ? (
          <button type="button" disabled={busy} onClick={onPasteKey} className={secondary}>
            <KeyRound size={12} /> {t('connections.signing.pasteKey')}
          </button>
        ) : (
          <>
            <button type="button" disabled={busy} onClick={onReplace} className={secondary}>
              <RefreshCw size={12} /> {t('connections.signing.replace')}
            </button>
            <button type="button" disabled={busy} onClick={onRemove} className={secondary}>
              <X size={12} /> {t('connections.signing.remove')}
            </button>
          </>
        )}
      </div>
    </div>
  )
}
